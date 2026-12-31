// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// A controller's owner chunks go as C = 1 for a carried finish only when the chunk carries it (s191). The carry of a finish the
// server already ran waits a round trip for the acknowledgement of the chunk that carried it, and every owner chunk of that wait
// went as C = 1: at a 16-frame trip a hero select pick (0x0C90's one-frame state 85 and its finish) gave the controller 17 C = 1
// frames in a row. Each undoes the client's records of the controller and re-simulates them, making and removing no cosmetic
// entity, so the hero select's preview models were drawn on top of each other and stayed standing in the game world.
func TestS191AControllersPicksGoWithOneConfirmationAtAHighPing(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		trip int
	}{{"near", 1}, {"256 ms", 16}} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			deps := testDeps(t)
			game, ok := deps.Maps.Find(guidname.MapWatchpointGibraltar, guidname.ModeEscort, "Escort", false, []int{3, 3})
			if !ok {
				t.Skip("no Gibraltar Escort in the map list")
			}
			a := newCustomBench(t, game, Custom{On: true})
			p := a.join(1, "Mugi", 0)
			q := a.join(2, "Mate", 0)
			view := viewOf(t, a, p)
			a.ackDelay(p, tc.trip, nil)
			a.spawn(p)
			a.spawn(q)
			a.run(1)
			seen := len(view.Entity(p.entity).Applied)
			for _, hero := range []uint64{strikeHero, chargeHero, strikeHero} {
				a.pick(p, hero)
				a.pick(q, chargeHero)
				a.run(1)
			}
			var ticks []int
			for _, applied := range view.Entity(p.entity).Applied[seen:] {
				if applied.Frame.Owner && applied.Frame.Correction {
					ticks = append(ticks, applied.Tick)
				}
			}
			if len(ticks) > 4 {
				t.Errorf("%d controller frames with C = 1 over three picks (ticks %v), want at most 4", len(ticks), ticks)
			}
		})
	}
}
