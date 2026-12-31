// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"math/rand/v2"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/testutil"
)

// simulateQueue runs a crowd through Quick Play's role queue (full teams, 2 of each role a team) on a fake clock, with
// the matchmaker's own waits, roster search and accuracy record and no game server: a player arrives every arrival on
// average, picks a role by the mix (none: All Roles), is shown the card's waits as they are then, and is matched when
// the searching players fill a roster, or gives up after patience. It returns the matchmaker, to read its accuracy.
func simulateQueue(t *testing.T, seed uint64, hours int, arrival, patience time.Duration, mix map[int]float64) *Matchmaker {
	t.Helper()
	data := testutil.DataDir(t)
	rules, err := LoadRules(filepath.Join(data, "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	maps, err := catalog.LoadGameMaps(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	card := uint64(guidname.CardQuickPlay)
	m := New(quietEnv{}, maps, rules, Settings{})
	now := time.Unix(1e9, 0)
	m.Now = func() time.Time { return now }
	r := rules[card]
	human := r.Rulesets[0]
	human.TeamSizes = r.HumanSizes(human.TeamSizes, human.FreeForAll)

	rng := rand.New(rand.NewPCG(seed, seed^0x9E3779B97F4A7C15))
	step := time.Second
	p := float64(step) / float64(arrival)
	var id uint64
	end := now.Add(time.Duration(hours) * time.Hour)
	for ; now.Before(end); now = now.Add(step) {
		arrived := rng.Float64() < p
		if arrived {
			id++
			var picks []int
			x, sum := rng.Float64(), 0.0
			for _, role := range []int{1, 2, 3, 0} {
				if sum += mix[role]; x < sum {
					if role != 0 {
						picks = []int{role}
					}
					break
				}
			}
			// What the card shows when the player searches: the waits as worked out now.
			in := m.waitInputOf(card)
			in.rooms = nil
			m.tickets = append(m.tickets, &Ticket{Card: card, Since: float64(now.UnixNano()) / 1e9,
				Members: []Member{{&accounts.Account{ID: id}, picks}}, shown: in.estimates()})
		}
		for arrived { // only a new player can fill a roster the queue did not fill before
			if simRoleShort(m.tickets, r.Roles, len(human.TeamSizes)) {
				break // a role has too few players: no roster, and its search would run to its step limit
			}
			roster := BuildRoster(m.tickets, human, r.Roles, 0, nil)
			if roster == nil {
				break
			}
			var taken []*Ticket
			for _, team := range roster.Teams {
				for _, seat := range team {
					m.recordWait(card, seat.Role, seat.Ticket.Since, false)
					m.noteAccuracy(card, seat.Ticket.shown, seat.Ticket.Members[0].Roles, seat.Ticket.Since, false)
					taken = append(taken, seat.Ticket)
				}
			}
			for _, tk := range taken {
				m.noteSearch(tk)
			}
			m.tickets = slices.DeleteFunc(m.tickets, func(tk *Ticket) bool { return slices.Contains(taken, tk) })
		}
		cutoff := float64(now.Add(-patience).UnixNano()) / 1e9
		m.tickets = slices.DeleteFunc(m.tickets, func(tk *Ticket) bool {
			if tk.Since < cutoff {
				m.noteSearch(tk) // gave up
				return true
			}
			return false
		})
	}
	return m
}

// simRoleShort says whether too few of the searching players can play some role to fill its slots in every team.
func simRoleShort(tickets []*Ticket, roles map[int]int, teams int) bool {
	can := map[int]int{}
	for _, tk := range tickets {
		for _, member := range tk.Members {
			for _, role := range member.picks() {
				can[role]++
			}
		}
	}
	for role, n := range roles {
		if can[role] < n*teams {
			return true
		}
	}
	return false
}

func accuracyOf(rows []AccuracyRow, pick string) (AccuracyRow, bool) {
	for _, r := range rows {
		if r.Pick == pick && !r.Pass {
			return r, true
		}
	}
	return AccuracyRow{}, false
}

// Catches: role waits that do not follow the real ones. A steady crowd where damage is wanted twice as much as its
// seats: after hours of it, the damage card shows a longer wait than the tank card, damage players really wait longer
// than tank players, and each card's shown wait is near its players' real wait. The numbers it measures are logged;
// the bounds hold them with room, so a change that makes the cards worse fails here.
func TestSimulatedCrowdWaitsTrackRealWaits(t *testing.T) {
	t.Parallel()
	m := simulateQueue(t, 7, 8, 12*time.Second, 12*time.Minute, map[int]float64{1: 0.5, 2: 0.15, 3: 0.25, 0: 0.10})
	rows := m.QueueAccuracy()
	for _, r := range rows {
		t.Logf("%-7s players %3d (no wait shown %3d): shown %4d s, waited %4d s, bias %+5d s, error %4d s, kept %3.0f%%",
			r.Pick, r.Players, r.NoEstimate, r.Shown, r.Waited, r.Bias, r.Error, 100*r.Kept)
	}
	damage, ok1 := accuracyOf(rows, "damage")
	tank, ok2 := accuracyOf(rows, "tank")
	if !ok1 || !ok2 || damage.Players < 50 || tank.Players < 50 {
		t.Fatalf("too few matched players to judge: %+v", rows)
	}
	if damage.Shown <= tank.Shown {
		t.Errorf("damage card shows %d s, tank %d s: the crowded role should show longer", damage.Shown, tank.Shown)
	}
	if damage.Waited <= tank.Waited {
		t.Errorf("damage players waited %d s, tank %d s: the crowd is not crowded", damage.Waited, tank.Waited)
	}
	for _, r := range []AccuracyRow{damage, tank} {
		limit := max(90, r.Waited/2) // within a minute and a half, or half the real wait
		if r.Error > limit {
			t.Errorf("%s: shown %d s against a real %d s, error %d s, want at most %d s", r.Pick, r.Shown, r.Waited, r.Error, limit)
		}
	}
}
