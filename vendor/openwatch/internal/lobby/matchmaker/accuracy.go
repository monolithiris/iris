// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"cmp"
	"slices"
	"time"

	"openwatch/internal/content"
)

// How close the role cards' waits come to the real ones. A ticket keeps the card's waits its party was shown when its
// search started (the last 56200 the lobby sent for the card). When a match takes one of its players, the wait the
// card showed for that player's picks is set against how long they really waited: logged, and kept per card, pick and
// pass for the admin act queue.accuracy.
//
// The wait shown for a player's picks is the one role card they picked (with a pass spent on it: its wait with a
// pass), the shortest of the cards they picked, or the flex card for every role. A card that showed no wait is
// counted apart: the client drew no time, so there is no promise to check.

const (
	accuracySamples = 200            // the comparisons kept per card, pick and pass
	accuracyMaxAge  = 24 * time.Hour // older ones are dropped
)

type accuracyKey struct {
	card uint64
	pick int // a role number, or anyRoleWait for several roles or every role
	pass bool
}

type accuracySample struct {
	at     time.Time
	shown  int // seconds; 0: the card showed no wait
	waited int // seconds
}

// AccuracyRow is how close a card's shown waits came to the real ones for one pick, over its recent matched players.
type AccuracyRow struct {
	Card       uint64
	Pick       string // damage, tank, support or flex (several roles or every role)
	Pass       bool   // players who had spent a priority pass
	Players    int    // matched players whose card showed a wait
	NoEstimate int    // matched players whose card showed no wait
	Shown      int    // median shown wait, seconds
	Waited     int    // median real wait, seconds
	Bias       int    // median of real minus shown: above 0, the card promised too short a wait
	Error      int    // median of the gap between real and shown, either way
	Kept       float64
}

// shownWaits are the card's waits as the lobby last sent them, else as counted now: what a party that starts a search
// was shown. The caller holds m.mu.
func (m *Matchmaker) shownWaits(card uint64) []content.RoleWait {
	if last, ok := m.waits.last[card]; ok {
		return slices.Clone(last.waits)
	}
	return m.waitInputOf(card).counted()
}

// shownFor is the wait the client drew for these picks, and the pick it is kept under.
func shownFor(waits []content.RoleWait, picks []int, pass bool) (int, int) {
	seconds := func(number int) (content.RoleWait, bool) {
		for i, r := range waitRoles {
			if r.number == number && i < len(waits) {
				return waits[i], true
			}
		}
		return content.RoleWait{}, false
	}
	if len(picks) == 1 {
		w, _ := seconds(picks[0])
		if pass && w.WithPass > 0 {
			return picks[0], w.WithPass
		}
		return picks[0], w.Seconds
	}
	if len(picks) == 0 || len(picks) >= len(waitRoles)-1 {
		w, _ := seconds(anyRoleWait)
		return anyRoleWait, w.Seconds
	}
	shortest := -1
	for _, p := range picks {
		if w, ok := seconds(p); ok && (shortest < 0 || w.Seconds < shortest) {
			shortest = w.Seconds
		}
	}
	return anyRoleWait, max(0, shortest)
}

// noteAccuracy sets the wait a player was shown against their real one, at the pop that takes them. The caller holds
// m.mu.
func (m *Matchmaker) noteAccuracy(card uint64, shown []content.RoleWait, picks []int, since float64, pass bool) {
	now := m.now()
	pick, seconds := shownFor(shown, picks, pass)
	waited := int(max(0, float64(now.UnixNano())/1e9-since) + 0.5)
	if m.accuracy == nil {
		m.accuracy = map[accuracyKey][]accuracySample{}
	}
	key := accuracyKey{card, pick, pass}
	kept := append(m.accuracy[key], accuracySample{now, seconds, waited})
	m.accuracy[key] = kept[max(0, len(kept)-accuracySamples):]
	if seconds == 0 {
		m.env.Infof("[MM] Card 0x%X %s wait: no wait shown, waited %d s", card, roleName(pick), waited)
		return
	}
	m.env.Infof("[MM] Card 0x%X %s wait: shown %d s, waited %d s (%+d s)", card, roleName(pick), seconds, waited, waited-seconds)
}

// kept says whether a real wait fell within what the card showed: the client draws a wait as the minute it is under
// ("< 1 MIN" for 30 s, "< 3 MINS" for 150 s), and "> 20 MINS" past its band.
func kept(shown, waited int) bool {
	if over := content.CapRoleWaitSeconds(1 << 30); shown >= over {
		return waited >= over-1
	}
	return waited < (shown/60+1)*60
}

// QueueAccuracy is how close each card's shown waits came to the real ones, by pick and pass, over the players its
// matches took in the last day (at most accuracySamples each).
func (m *Matchmaker) QueueAccuracy() []AccuracyRow {
	m.mu.Lock()
	defer m.mu.Unlock()
	cutoff := m.now().Add(-accuracyMaxAge)
	var rows []AccuracyRow
	for key, samples := range m.accuracy {
		row := AccuracyRow{Card: key.card, Pick: roleName(key.pick), Pass: key.pass}
		var shown, waited, bias, gap []int
		keptN := 0
		for _, s := range samples {
			if s.at.Before(cutoff) {
				continue
			}
			if s.shown == 0 {
				row.NoEstimate++
				continue
			}
			shown, waited = append(shown, s.shown), append(waited, s.waited)
			bias = append(bias, s.waited-s.shown)
			gap = append(gap, max(s.waited-s.shown, s.shown-s.waited))
			if kept(s.shown, s.waited) {
				keptN++
			}
		}
		row.Players = len(shown)
		if row.Players+row.NoEstimate == 0 {
			continue
		}
		if row.Players > 0 {
			row.Shown, row.Waited, row.Bias, row.Error = median(shown), median(waited), median(bias), median(gap)
			row.Kept = float64(keptN) / float64(row.Players)
		}
		rows = append(rows, row)
	}
	slices.SortFunc(rows, func(a, b AccuracyRow) int {
		if c := cmp.Compare(a.Card, b.Card); c != 0 {
			return c
		}
		if c := cmp.Compare(a.Pick, b.Pick); c != 0 {
			return c
		}
		return cmp.Compare(boolInt(a.Pass), boolInt(b.Pass))
	})
	return rows
}

// median is the middle value (the lower of the two middle ones for an even count).
func median(values []int) int {
	s := slices.Clone(values)
	slices.Sort(s)
	return s[(len(s)-1)/2]
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// noteAccuracyOf is noteAccuracy for a player a pop took. The caller holds m.mu.
func (m *Matchmaker) noteAccuracyOf(e entry) {
	id := e.player.Account().ID
	i := slices.IndexFunc(e.ticket.Members, func(member Member) bool { return member.Account.ID == id })
	if i < 0 {
		return
	}
	var picks []int
	if roles := e.ticket.Members[i].Roles; len(roles) > 0 {
		picks = roles
	}
	pass := e.ticket.Party != nil && e.ticket.Party.PassesTaken[id]
	m.noteAccuracy(e.ticket.Card, e.ticket.shown, picks, e.ticket.Since, pass)
}
