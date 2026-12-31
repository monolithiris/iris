// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
)

// priorityMatch is a match for the choice of what an admin's match cancels.
type priorityMatch struct {
	Match
	id      gamehost.MatchID
	players []Player
	ranked  bool
	over    bool
}

func (m *priorityMatch) ID() gamehost.MatchID { return m.id }
func (m *priorityMatch) Players() []Player    { return m.players }
func (m *priorityMatch) Ranked() bool         { return m.ranked }
func (m *priorityMatch) Ended() bool          { return false }
func (m *priorityMatch) GameOver() bool       { return m.over }

// running is a match of a priority test: its players' accounts, and what it counts for.
type running struct {
	players  []uint64
	admins   []uint64
	gone     []uint64
	ranked   bool
	over     bool
	reserved float64
	skipped  float64
}

// people are n accounts of no other match.
func people(match, n int) []uint64 {
	out := make([]uint64, n)
	for i := range out {
		out[i] = uint64(match*100 + i)
	}
	return out
}

// priorityServer is a server that runs these matches, numbered from 1, oldest first; its runners have no goroutines.
func priorityServer(c Capacity, matches []running) *Server {
	s := New(Config{Log: logx.New(io.Discard), Capacity: c})
	s.detached = true
	for i, x := range matches {
		m := &priorityMatch{id: gamehost.MatchID{int64(i + 1)}, ranked: x.ranked, over: x.over}
		r := s.newRunner()
		r.id, r.match, r.reserved = m.id, m, x.reserved
		if r.reserved == 0 {
			r.reserved = 1
		}
		r.publishSkipped(x.skipped)
		for _, account := range x.players {
			m.players = append(m.players, &cancelPlayer{account: account, gone: slices.Contains(x.gone, account)})
		}
		for _, account := range x.admins {
			r.admins[account] = true
		}
		s.runners = append(s.runners, r)
	}
	return s
}

func idsOf(runners []*runner) []int {
	var out []int
	for _, r := range runners {
		out = append(out, int(r.id[0]))
	}
	slices.Sort(out)
	return out
}

const mb = uint64(1) << 20

// Which matches go for an admin's: never an admin's, never one that is over, no ranked one while others are enough, the fewest players
// first, then the youngest, one that is enough before several, and none at all when all of them together are not enough. A match the
// admin and its group leave empty has its room back without a cancel.
func TestWhichMatchesGoForAnAdmins(t *testing.T) {
	limit := func(n int) Capacity { return Capacity{Cores: 100, MaxMatches: n} }
	cores := func(n int) Capacity { return Capacity{Cores: n} }
	memory := func(live, limit uint64) Capacity {
		return Capacity{Cores: 100, Memory: func() (uint64, uint64) { return live, limit }}
	}
	full := func(n int) running { return running{players: people(n, 12)} }
	ranked := func(n int) running { return running{players: people(n, 2), ranked: true} }
	admins := func(n int) running { return running{players: people(n, 2), admins: people(n, 1)} }
	for _, c := range []struct {
		name     string
		capacity Capacity
		wait     time.Duration
		matches  []running
		seats    int
		want     []int
		refused  error
	}{
		{"the limit, the fewest players", limit(3), 0, []running{full(1), {players: people(2, 3)}, full(3)}, 12, []int{2}, nil},
		{"the youngest of equals", limit(3), 0, []running{full(1), full(2), {players: people(3, 12), gone: nil}}, 12, []int{3}, nil},
		{"a player who left does not count", limit(2), 0, []running{{players: people(1, 4), gone: people(1, 3)}, {players: people(2, 2)}}, 12, []int{1}, nil},
		{"ranked is avoided", limit(2), 0, []running{ranked(1), full(2)}, 12, []int{2}, nil},
		{"ranked is taken last", limit(2), 0, []running{ranked(1), admins(2)}, 12, []int{1}, nil},
		{"never an admin's", limit(2), 0, []running{admins(1), admins(2)}, 12, nil, gamehost.ErrMatchLimit},
		{"an admin who left protects nothing", limit(1), 0, []running{{players: people(1, 2), admins: people(1, 1), gone: people(1, 1)}}, 12, []int{1}, nil},
		{"never one that is over", limit(2), 0, []running{{players: people(1, 2), over: true}, admins(2)}, 12, nil, gamehost.ErrMatchLimit},
		{"a lone player's small match is enough for the limit", limit(2), 0, []running{full(1), {players: people(2, 1), reserved: 1. / 12}}, 12, []int{2}, nil},
		{"and frees too little for the cores", cores(2), 0, []running{{players: people(1, 12), reserved: 23. / 12}, {players: people(2, 1), reserved: 1. / 12}}, 12, []int{1}, nil},
		{"one match before several", cores(2), 0, []running{{players: people(1, 6), reserved: 0.5}, {players: people(2, 6), reserved: 0.5}, full(3)}, 12, []int{3}, nil},
		{"several when no single one is enough", cores(2), 0,
			[]running{{players: people(1, 6), reserved: 0.5}, {players: people(2, 5), reserved: 0.5}, {players: people(3, 1), reserved: 0.1}, {players: people(4, 1), admins: people(4, 1), reserved: 0.9}}, 12, []int{1, 2}, nil},
		{"others together before a ranked one", cores(2), 0,
			[]running{{players: people(1, 2), ranked: true}, {players: people(2, 6), reserved: 0.5}, {players: people(3, 6), reserved: 0.5}}, 12, []int{2, 3}, nil},
		{"not enough together", cores(2), 0, []running{{players: people(1, 6), reserved: 0.5}, {players: people(2, 12), admins: people(2, 1), reserved: 1.5}}, 12, nil, gamehost.ErrNoCores},
		{"memory by the live heap, one match's worth", memory(2457*mb, 4096*mb), 0, []running{full(1), full(2)}, 12, []int{2}, nil},
		{"memory, two matches' worth", memory(2457*mb+matchMemory, 4096*mb), 0, []running{full(1), full(2), full(3)}, 12, []int{2, 3}, nil},
		{"memory, not enough together", memory(4096*mb, 4096*mb), 0, []running{full(1), full(2), admins(3)}, 12, nil, gamehost.ErrNoMemory},
		{"busy, one is enough", cores(100), contended, []running{{players: people(1, 12), skipped: 0.1}, {players: people(2, 12), skipped: 0.1}, {players: people(3, 12), skipped: 0.1}}, 12, []int{3}, nil},
		{"busy with admins' matches", cores(100), contended, []running{{players: people(1, 2), admins: people(1, 1), skipped: 0.1}, {players: people(2, 2), admins: people(2, 1), skipped: 0.1}}, 12, nil, gamehost.ErrBusy},
		{"the group's own match, left empty", limit(2), 0, []running{full(1), {players: people(9, 2), admins: people(9, 1)}}, 12, []int{}, nil},
		{"left empty after its end", limit(1), 0, []running{{players: people(9, 2), admins: people(9, 1), over: true}}, 12, []int{}, nil},
		{"the group's own match, with others in it", limit(1), 0, []running{{players: append(people(9, 2), 7, 8), admins: people(9, 1)}}, 12, []int{1}, nil},
		{"and with another admin in it", limit(1), 0, []running{{players: append(people(9, 2), 7), admins: append(people(9, 1), 7)}}, 12, nil, gamehost.ErrMatchLimit},
	} {
		s := priorityServer(c.capacity, c.matches)
		s.waitedForThreads(c.wait)
		c1, perCore := s.capacity()
		if err := s.refusal(c1, perCore, c1.share(c.seats), nil, 0); err == nil {
			t.Errorf("%s: the server has room without a cancel", c.name)
			continue
		}
		going := []gamehost.PlayerSpec{{Account: 900, Admin: true}, {Account: 901}}
		cost, gone, err := s.admitPriority(c.seats, going)
		if c.refused != nil {
			if !errors.Is(err, c.refused) || len(gone) != 0 || len(s.yields) != 0 || s.admitting != 0 || s.admittingMatches != 0 {
				t.Errorf("%s: %v with %v to go, %d yield, %.2f reserved; want %v and nothing changed", c.name, err, idsOf(gone), len(s.yields), s.admitting, c.refused)
			}
			continue
		}
		if err != nil || !slices.Equal(idsOf(gone), c.want) || cost <= 0 || s.admittingMatches != 1 {
			t.Errorf("%s: matches %v go (%v), want %v", c.name, idsOf(gone), err, c.want)
		}
	}
}

// A second admin's match takes no more than its own room while the first one's is being made and once it runs: what the first got is
// gone already, though the live heap still holds it. When the first fails, its matches count again. Catches: match after match
// cancelled for one admin's, and two admins who count on the same match.
func TestTwoAdminsEachTakeTheirOwnRoom(t *testing.T) {
	collected := time.Now().Add(-time.Minute)
	lastCollection = func() time.Time { return collected }
	t.Cleanup(func() { lastCollection = func() time.Time { return gcStats().LastGC } })
	matches := []running{{players: people(1, 12)}, {players: people(2, 12)}, {players: people(3, 12)}, {players: people(4, 12)}}
	limit := 4096 * mb
	live := uint64(memoryShare * float64(limit)) // room for no more, and for one when one has gone
	s := priorityServer(Capacity{Cores: 100, Memory: func() (uint64, uint64) { return live, limit }}, matches)
	first, gone, err := s.admitPriority(12, []gamehost.PlayerSpec{{Account: 900}})
	if err != nil || !slices.Equal(idsOf(gone), []int{4}) {
		t.Fatalf("the first admin: %v go (%v), want the youngest", idsOf(gone), err)
	}
	second, more, err := s.admitPriority(12, []gamehost.PlayerSpec{{Account: 901}})
	if err != nil || !slices.Equal(idsOf(more), []int{3}) {
		t.Fatalf("the second admin while the first match is made: %v go (%v), want one more", idsOf(more), err)
	}
	attached := func(f func()) { // admit and admitted do nothing on an offline server
		s.detached = false
		defer func() { s.detached = true }()
		f()
	}
	attached(func() {
		if _, err := s.admit(12); !errors.Is(err, gamehost.ErrNoMemory) {
			t.Errorf("a match without priority meanwhile: %v, want it refused", err)
		}
		s.keep(more) // the second one's match could not be made
		s.admitted(second, nil)
	})
	_, more, err = s.admitPriority(12, []gamehost.PlayerSpec{{Account: 901}})
	if err != nil || !slices.Equal(idsOf(more), []int{3}) {
		t.Fatalf("the second admin again: %v go (%v), want the same match", idsOf(more), err)
	}
	attached(func() { s.admitted(first, nil) })
	for _, r := range slices.Concat(gone, more) {
		s.forget(r)
	}
	if held := s.heldByYields(); held != 2 {
		t.Errorf("the heap holds %d matches that left, want 2 until a collection", held)
	}
	collected = time.Now().Add(time.Millisecond)
	if held := s.heldByYields(); held != 0 || len(s.yields) != 0 {
		t.Errorf("after a collection the heap holds %d matches that left", held)
	}
}
