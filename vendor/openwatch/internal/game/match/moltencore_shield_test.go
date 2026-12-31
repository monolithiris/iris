// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches (issue 705): Molten Core turned round or slowed by a shield it is thrown away from. A blob that starts within its own
// radius of Reinhardt's shield meets it at distance 0, or beside the middle where it leaves the shield's grown face. Thrown at
// the shield from the same places it still turns back.
func TestAMoltenCoreAtAShieldAtHandFliesOffItAndTurnsBackFromIt(t *testing.T) {
	t.Parallel()
	for _, at := range []struct{ side, gap float64 }{ // from the holder: nearer than 1.3 the blobs start behind the shield
		{0, 1.4}, {-1.2, 1.35}, {-1.2, 1.4}, {-1.2, 1.45}, {-1.2, 1.5}, {1.2, 1.35}, {1.2, 1.4}, {1.2, 1.45}, {1.2, 1.5}, {0, 2.5},
	} {
		for _, into := range []bool{false, true} {
			speeds := moltenCoreSpeeds(t, at.side, at.gap, into)
			if len(speeds) == 0 {
				t.Errorf("%.2f m aside, %.2f m ahead, into the shield %v: no blob was thrown", at.side, at.gap, into)
			}
			for _, v := range speeds {
				if into && v <= 0 || !into && v < 39 {
					t.Errorf("%.2f m aside, %.2f m ahead, into the shield %v: a blob goes at %.1f m/s away from it", at.side, at.gap, into, v)
				}
			}
		}
	}
}

// moltenCoreSpeeds throws Molten Core from side metres aside and gap metres ahead of a Reinhardt with his shield up, into the
// shield or straight away from it, and gives each blob's speed away from the shield 5 ticks after it was thrown.
func moltenCoreSpeeds(t *testing.T, side, gap float64, into bool) []float64 {
	t.Helper()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice(sizes)) },
		sceneHero{"Holder", heroNamed(t, "Reinhardt"), 0}, sceneHero{"Torbjorn", guidname.HeroTorbjorn, 1})
	rein, torb := s.order[0], s.order[1]
	s.placeFrom(rein, rein, [3]float64{0, 0, 30})
	s.placeFrom(torb, rein, [3]float64{0, 0, gap})
	away := hk20Yaw(rein, torb)
	look := away
	if into {
		look = hk20Yaw(torb, rein)
	}
	s.placeFrom(torb, rein, [3]float64{side, 0, gap})
	tick := func(buttons int) {
		s.drive(0.016, actor{rein, steady(input{yaw: away, buttons: btnSecondary, held: true})},
			actor{torb, steady(input{yaw: look, buttons: buttons, held: true})})
	}
	for range 60 {
		tick(0)
	}
	if _, err := s.a.m.FillUltimate(torb, 1); err != nil {
		t.Fatal(err)
	}
	for range 12 {
		tick(0)
	}
	for range 60 {
		tick(btnUltimate)
	}
	ahead := torb.mover.Position[2] - rein.mover.Position[2]
	var speeds []float64
	age := map[uint32]int{}
	for i := range 60 {
		tick(map[bool]int{true: btnPrimary}[i < 30])
		for _, r := range s.a.m.combat.Rockets() {
			if r.Flight.Bounce == nil {
				continue
			}
			if age[r.Entity]++; age[r.Entity] == 5 {
				speeds = append(speeds, r.Velocity[2]*ahead/max(ahead, -ahead))
			}
		}
	}
	return speeds
}
