// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: D.Va's Defense Matrix (the secondary, held) not eating the projectiles fired into it (os2 sweep, 2026-10-29:
// "starts no state", which was the sweep reading the parked pilot's graphs, not the mech's). A Pharah 8 m ahead fires
// rockets at the mech for 1.5 s: with the matrix held the mech loses no health, without it the rockets hurt it.
func TestDVasDefenseMatrixEatsRocketsFiredIntoIt(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	dva, pharah := heroGUID(t, deps, "D.Va"), heroGUID(t, deps, "Pharah")
	run := func(matrix bool) (float64, string) {
		sizes := [2]int{1, 1}
		s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
			sceneHero{"Alpha", dva, 0}, sceneHero{"Bravo", pharah, 1})
		a, foe := s.order[0], s.order[1]
		s.acked = map[*Player]int{}
		for i := 0; i < 20 && a.handingOver(); i++ {
			s.drive(0.1, actor{a, steady(input{})}, actor{foe, steady(input{})})
		}
		if a.driven() == nil {
			t.Fatalf("D.Va's controls never reached the mech")
		}
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(foe, a, [3]float64{0, 0, 8})
		before := os1Graphs(a)
		h0 := healthOf(s, a)
		mine := input{held: true}
		if matrix {
			mine.buttons = 0x02
		}
		s.drive(0.3, actor{a, steady(mine)}, actor{foe, steady(input{yaw: 32768})})
		s.drive(1.5, actor{a, steady(mine)}, actor{foe, steady(input{buttons: btnPrimary, held: true, yaw: 32768})})
		return h0 - healthOf(s, a), os1New(before, os1Graphs(a))
	}
	open, _ := run(false)
	eaten, graphs := run(true)
	t.Logf("mech loss: open %.0f, matrix %.0f (new graphs %s)", open, eaten, graphs)
	if open <= 0 {
		t.Fatalf("Pharah's rockets never hurt the open mech (%.0f): the setup aims wrong", open)
	}
	if eaten != 0 {
		t.Errorf("the mech lost %.0f with Defense Matrix held: the rockets were not eaten", eaten)
	}
}
