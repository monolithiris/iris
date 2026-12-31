// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: Tracer killed by her own Pulse Bomb while she Recalls. Recall's PhaseOut (0x1A n3) is of m_type ENEMY_AND_FRIENDLY,
// out of everyone's reach, and phasedFrom let the body's own blast through. She sticks the bomb on an enemy 2 m ahead,
// Recalls 0.3 s later (phased from one frame after the press for #215 = 0.9 s) and stands where she was, so the blast at
// the fuse's end meets her inside the phase. The control without Recall takes the blast.
func TestRecallKeepsTracersOwnPulseBombOff(t *testing.T) {
	t.Parallel()
	for _, recall := range []bool{true, false} {
		name := "recall"
		if !recall {
			name = "no recall"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
				sceneHero{"Alpha", guidname.HeroTracer, 0}, sceneHero{"Bravo", guidname.HeroWinston, 1})
			a, e := s.order[0], s.order[1]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(e, a, [3]float64{0, 0, 2})
			s.drive(3.2, actor{a, steady(input{})}, actor{e, steady(input{})}) // Recall's 3 s of history all here
			a.bodyScript.SetUltCharge(a.bodyScript.UltCost())
			h0 := healthOf(s, a)
			s.drive(0.3, actor{a, steady(input{buttons: zBtnUltimate})}, actor{e, steady(input{})})
			press := input{}
			if recall {
				press.buttons = btnAbility2
			}
			s.drive(0.1, actor{a, steady(press)}, actor{e, steady(input{})})
			s.drive(1.5, actor{a, steady(input{})}, actor{e, steady(input{})})
			lost := h0 - healthOf(s, a)
			if s.a.m.combat.IsDead(a) {
				lost = h0
			}
			if recall && lost > 0 {
				t.Fatalf("Tracer lost %.0f of %.0f to her own Pulse Bomb during Recall", lost, h0)
			}
			if !recall && lost <= 0 {
				t.Fatalf("no Recall: her own Pulse Bomb 2 m away did not hurt her (health %.0f)", healthOf(s, a))
			}
		})
	}
}
