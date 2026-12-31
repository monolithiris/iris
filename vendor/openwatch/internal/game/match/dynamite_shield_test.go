// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches (issue 691): Ashe's Dynamite going through a raised shield. It bounces off the enemy it meets, and a shield turned it by the way
// out of its middle, not by its face, so it flew on inward, lay at Reinhardt's feet and burnt him and the player behind him.
func TestADynamiteTurnsBackFromARaisedShield(t *testing.T) {
	t.Parallel()
	sizes := [2]int{2, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice(sizes)) },
		sceneHero{"Holder", heroNamed(t, "Reinhardt"), 0}, sceneHero{"Behind", guidname.HeroSoldier76, 0}, sceneHero{"Ashe", heroNamed(t, "Ashe"), 1})
	rein, behind, ashe := s.order[0], s.order[1], s.order[2]
	s.placeFrom(rein, rein, [3]float64{0, 0, 30})
	s.placeFrom(behind, rein, [3]float64{0, 0, -3})
	s.placeFrom(ashe, rein, [3]float64{0, 0, 9})
	at := rein.mover.Position
	at[1] += bodyMiddle(s, rein)
	yaw, pitch := aimFromEye(ashe, at)
	const dynamite = 0x0400000000002533
	toward := func(v [3]float64) float64 { // how fast v goes from Ashe to Reinhardt
		from, to := ashe.mover.Position, rein.mover.Position
		return (v[0]*(to[0]-from[0]) + v[2]*(to[2]-from[2])) / 9
	}
	tick := func(buttons int) {
		s.drive(0.016, actor{rein, steady(input{yaw: hk20Yaw(rein, ashe), buttons: btnSecondary, held: true})},
			actor{behind, steady(input{})}, actor{ashe, steady(input{yaw: yaw, pitch: pitch, buttons: buttons, held: true})})
	}
	for range 60 {
		tick(0)
	}
	health := func(p *Player) float64 { return s.a.m.combat.Vitals(p.body).Total() }
	wasRein, wasBehind := health(rein), health(behind)
	thrown, turned := false, false
	for i := range 60 * 6 {
		if i < 3 {
			tick(btnAbility2)
		} else {
			tick(0)
		}
		for _, r := range s.a.m.combat.Rockets() {
			if r.Definition != dynamite {
				continue
			}
			v := toward([3]float64(r.Velocity))
			thrown = thrown || v > 20
			if thrown && v < 20 && !turned {
				turned = true
				if v > 0 {
					t.Errorf("the Dynamite goes on at %.1f m/s behind the shield it met, want it turned back", v)
				}
			}
		}
	}
	if !thrown || !turned {
		t.Fatalf("the Dynamite was thrown %v and met the shield %v", thrown, turned)
	}
	if now := health(rein); now != wasRein {
		t.Errorf("Reinhardt behind his shield has %.0f health of %.0f", now, wasRein)
	}
	if now := health(behind); now != wasBehind {
		t.Errorf("the player behind the shield has %.0f health of %.0f", now, wasBehind)
	}
}
