// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: Meteor Strike landing beside an enemy put Doomfist 0.7 m over the floor and held him there (playtest 20261107-1032,
// Lijiang Control Center, four landings, each a break counter +1 the stock client did not make, the client falling and being
// corrected for 1.2 s). The landing cast 0xC51 n584 (radius 0.7 from the feet + 0.7) began inside the enemy's capsule grown by
// the radius and met it at 0 m; Pos (n600) took that height, and n619's distance test sent the graph to the timed teleport n176.
// A thick cast that starts overlapping a body does not meet it (RayHitEntities).
func TestMeteorStrikeBesideAnEnemyLandsOnTheFloor(t *testing.T) {
	t.Parallel()
	sizes := [2]int{2, 1}
	hero := heroNamed(t, "Doomfist")
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", hero, 0}, sceneHero{"Charlie", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, ally, foe := s.order[0], s.order[1], s.order[2]
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0.5, 0, 0.6}) // beside the landing place, as the live run's enemies
	s.placeFrom(ally, a, [3]float64{-5, 0, -10})
	idle := []actor{{ally, steady(input{})}, {foe, steady(input{})}}
	s.drive(0.3, append([]actor{{a, steady(input{})}}, idle...)...)
	floor, b0 := a.mover.Position[1], a.mover.Break()
	drive := func(ticks, buttons int) {
		for range ticks {
			s.drive(0.016, append([]actor{{a, steady(input{held: true, buttons: buttons})}}, idle...)...)
			if a.mover.Break() != b0 {
				t.Errorf("tick %d: the body was teleported (break %d -> %d) to y %.3f, the floor %.3f", s.a.tick, b0, a.mover.Break(),
					a.mover.Position[1], floor)
				b0 = a.mover.Break()
			}
		}
	}
	drive(3, btnUltimate)
	drive(100, 0)
	drive(3, btnPrimary)
	drive(150, 0)
}
