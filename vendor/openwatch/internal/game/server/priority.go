// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"openwatch/internal/gamehost"
)

// An admin's match (gamehost.MapSpec.Priority) that a full machine refuses takes the room of other matches. They are chosen and their
// room is reserved in one step (admitPriority), so that nobody else takes it and two admins never count on the same match. They are
// cancelled only when the admin's match is made (cancelForAdmin): a call that failed or was given up on cancels nothing. All of it runs
// on the call's goroutine and the matches' own, so the lobby may hold its locks.

// candidate is a match that may be cancelled for an admin's.
type candidate struct {
	r       *runner
	ranked  bool
	players int // those who stay in it when the admin's match starts
}

func named(specs []gamehost.PlayerSpec, account uint64) bool {
	return slices.ContainsFunc(specs, func(p gamehost.PlayerSpec) bool { return p.Account == account })
}

// staying is how many players the match keeps when those in going leave it, and whether an admin is one of them.
func (r *runner) staying(going []gamehost.PlayerSpec) (players int, admin bool) {
	for _, p := range r.match.Players() {
		if !p.Gone() && !named(going, p.Account()) {
			players++
			admin = admin || r.admins[p.Account()]
		}
	}
	return players, admin
}

// ending reports whether the match is over or cancelled: it goes by itself.
func (r *runner) ending() bool {
	return r.broken || r.cancelled != 0 || r.match.Ended() || gameOver(r.match)
}

// admitPriority is admit for an admin's match that admit refused: it also returns the matches to cancel for its room, which count for
// nothing from now on. A match that only the new one's players are in ends when they go, so its room counts and it is not cancelled. With
// no matches whose room is enough it fails, and nothing changes.
func (s *Server) admitPriority(seats int, going []gamehost.PlayerSpec) (float64, []*runner, error) {
	var left []*runner // the matches that end without a cancel: the new one's players leave them empty, or they are cancelled already
	var all []candidate
	for _, r := range s.listedRunners() {
		r.do(func() { // a stuck match does not run it, and stays
			if r.match == nil {
				return
			}
			players, admin := r.staying(going)
			switch {
			case players == 0 || r.cancelled == 2:
				left = append(left, r)
			case !admin && !r.ending():
				all = append(all, candidate{r, r.match.Ranked(), players})
			}
		})
	}
	slices.Reverse(all) // the youngest first
	slices.SortStableFunc(all, func(a, b candidate) int {
		if a.ranked != b.ranked {
			if b.ranked {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.players, b.players)
	})
	c, perCore := s.capacity()
	live, limit := c.Memory()
	c.Memory = func() (uint64, uint64) { return live, limit } // one figure for every choice
	cost := c.share(seats)
	s.mu.Lock()
	defer s.mu.Unlock()
	taken := func(r *runner) bool { // it ended meanwhile, or makes room for another admin
		_, yields := s.yields[r.id]
		return yields || r.ended.Load() || !slices.Contains(s.runners, r)
	}
	left = slices.DeleteFunc(left, taken)
	all = slices.DeleteFunc(all, func(x candidate) bool { return taken(x.r) })
	held := s.heldByYields()
	refused := func(gone []candidate) error {
		without := slices.Clone(left)
		for _, x := range gone {
			without = append(without, x.r)
		}
		return s.refusal(c, perCore, cost, without, held+len(without))
	}
	gone, err := chooseFor(all, refused)
	if err != nil {
		return 0, nil, fmt.Errorf("%w; no other match can be cancelled for an admin's", err)
	}
	var yields []*runner
	for _, x := range gone {
		s.yields[x.r.id] = time.Time{}
		yields = append(yields, x.r)
	}
	s.admitting += cost
	s.admittingMatches++
	return cost, yields, nil
}

// chooseFor is the matches of all, best first, that are to go so that refused is nil: none, else a single one, else as few of the first
// as it takes. A ranked match is one of them only when the others are not enough.
func chooseFor(all []candidate, refused func([]candidate) error) ([]candidate, error) {
	err := refused(nil)
	if err == nil {
		return nil, nil
	}
	unranked := slices.IndexFunc(all, func(x candidate) bool { return x.ranked })
	if unranked < 0 {
		unranked = len(all)
	}
	for _, from := range [][]candidate{all[:unranked], all} {
		if refused(from) != nil {
			continue
		}
		for i := range from {
			if one := from[i : i+1]; refused(one) == nil {
				return one, nil
			}
		}
		n := 2
		for refused(from[:n]) != nil {
			n++
		}
		gone := slices.Clone(from[:n])
		for i := n - 2; i >= 0; i-- {
			if rest := slices.Delete(slices.Clone(gone), i, i+1); refused(rest) == nil {
				gone = rest
			}
		}
		return gone, nil
	}
	return nil, err
}

// heldByYields is how many cancelled matches the live heap still holds: their games need seconds to leave, and the heap is read as of the
// last collection. The caller holds s.mu.
func (s *Server) heldByYields() int {
	if len(s.yields) > 0 {
		last := lastCollection()
		for id, gone := range s.yields {
			if !gone.IsZero() && last.After(gone) {
				delete(s.yields, id)
			}
		}
	}
	return len(s.yields)
}

// yielding reports whether the match makes room for an admin's: nobody joins it any more.
func (s *Server) yielding(r *runner) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, yields := s.yields[r.id]
	return yields
}

// keep gives matches that admitPriority chose their room back: they go on.
func (s *Server) keep(matches []*runner) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range matches {
		delete(s.yields, r.id)
	}
}

// cancelForAdmin cancels the matches that admitPriority chose for m, which would have been refused with full. One that is over by now
// goes by itself, and one an admin came to meanwhile goes on. When nobody waits for m any more before the first cancel, it cancels none
// and returns why.
func (s *Server) cancelForAdmin(ctx context.Context, matches []*runner, m Match, going []gamehost.PlayerSpec, full error) error {
	var late error
	begun := false
	var names []string
	for _, p := range going {
		names = append(names, p.Name)
	}
	for _, r := range matches {
		cancelled := false
		r.do(func() {
			r.safely("cancel", func() {
				if !begun {
					late = ctx.Err()
				}
				if late != nil || r.match == nil || r.ending() {
					return
				}
				players, admin := r.staying(going)
				if admin {
					return
				}
				begun, cancelled = true, true
				s.cfg.Log.Infof("[game] %s on %s (%d players stay in it) is cancelled to make room for an admin's: %s on %s: %s. Without it: %v",
					labelOf(r.match), r.match.MapName(), players, m.Label(), m.MapName(), strings.Join(names, ", "), full)
				r.cancelTold(r.match, 0, going)
			})
		})
		if !cancelled {
			s.keep([]*runner{r})
			continue
		}
		time.AfterFunc(finishWait, func() { // a player the lobby did not take to the admin's match after all
			r.do(func() {
				r.safely("cancel", func() {
					if r.match != nil {
						r.sendFinishedHome(r.match)
					}
				})
			})
		})
	}
	return late
}
