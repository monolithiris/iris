// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// Catches: the RIP-Tire held inside Junkrat for its first 1.4 s. The tire's graph 0x233 holds it with an Attach (n160, under
// the 1.4 s Wait n73) to him with offset (0, 0, 0) and the kept-place path (m_softCharacterAttach) with a second point (0, 0, 1.4): the
// client's ground phase gives the body the velocity that takes it to the second point in one step, so it stands 1.4 m
// ahead of him. The server held it at the offset, his own feet: its create carried his place, the owner's view (component 44,
// the tire) sat in his body and the tire was hidden by him (rt1 shots rt1_tire_a..c).
func TestTheRipTireIsHeldAtItsSecondPointAheadOfJunkrat(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var hero uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Junkrat" {
			hero = h.GUID
		}
	}
	if hero == 0 {
		t.Skip("no Junkrat in the data")
	}
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) {
		d.Collision = floorLibrary(t, practice(sizes))
	}, sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	s.placeFrom(foe, a, [3]float64{8, 0, -6})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatalf("fill: %v", err)
	}
	idle := actor{foe, steady(input{})}
	s.drive(0.3, actor{a, steady(input{})}, idle)
	madeAt, ticks := -1, 0
	var gaps []float64
	s.a.onTick = func() {
		ticks++
		for _, e := range s.madeAll() {
			if uint32(e.Definition) != 0x039C || e.Gone() || e.Mover() == nil {
				continue
			}
			if madeAt < 0 {
				madeAt = ticks
			}
			// from its second step to just before the 1.4 s Wait ends
			if since := ticks - madeAt; since >= 3 && since <= 70 {
				t, j := e.Mover().Position, a.mover.Position
				gaps = append(gaps, math.Hypot(t[0]-j[0], t[2]-j[2]))
			}
		}
	}
	s.drive(2, actor{a, steady(input{buttons: btnUltimate})}, idle)
	if madeAt < 0 {
		t.Fatal("no RIP-Tire 039C was made")
	}
	if len(gaps) == 0 {
		t.Fatal("no held tick measured")
	}
	for i, g := range gaps {
		if math.Abs(g-1.4) > 0.15 {
			t.Fatalf("tick %d of the hold: the tire stands %.2f m from Junkrat, want 1.4 (its Attach's second point)", i+3, g)
		}
	}
	t.Logf("held %d ticks at %.2f..%.2f m", len(gaps), gaps[0], gaps[len(gaps)-1])
}
