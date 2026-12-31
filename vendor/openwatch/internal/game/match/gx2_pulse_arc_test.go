// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: Tracer's Pulse Bomb (0x0034 n1, entity 0x0045) thrown level without its launch model's lift (m_verticalOffset = var #7396,
// added by the client's spawn context to every model's direction; pj1 daef547d). The client's
// copy of a level throw on the Workshop Expanse floor (autotest gx2_tracer_pulse, run 20261101-030941, entxf/entpos of
// 0xA0101111) climbs (drawn from the hand: 0.71 -> 1.18 m, the server 1.37 m above the feet) and sticks to the floor 5.77 m ahead of Tracer; without the lift the server's bomb
// only falls, sticks short, and in golden nepal blew up on Tracer herself (A dead at tick 3422 on 4a8ee5cb).
func TestTracersPulseBombLevelThrowArcsAsTheClientsCopy(t *testing.T) {
	t.Parallel()
	const tracer uint64 = guidname.HeroTracer
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tracer, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(foe, a, [3]float64{0, 0, 40})
	a.bodyScript.SetUltCharge(a.bodyScript.UltCost())
	s.drive(0.5, actor{a, steady(input{})}, actor{foe, steady(input{})})
	start := a.mover.Position
	s.drive(0.1, actor{a, steady(input{buttons: zBtnUltimate})}, actor{foe, steady(input{})})
	peak, seen := -1e9, false
	for i := 0; i < 90; i++ {
		for _, r := range s.a.m.combat.Rockets() {
			if r.Definition != guidname.EntityPulseBomb {
				continue
			}
			seen = true
			peak = math.Max(peak, r.Position[1]-start[1])
			if r.Stuck {
				d := math.Hypot(r.Position[0]-start[0], r.Position[2]-start[2])
				t.Logf("stuck at %v, %.3f m ahead, peak %.3f m (Tracer at %v)", r.Position, d, peak, start)
				if math.Abs(d-5.77) > 0.2 {
					t.Fatalf("bomb stuck %.3f m ahead (peak %.3f m), the client copy 5.77 m ahead", d, peak)
				}
				return
			}
		}
		s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
	}
	t.Fatalf("no stuck Pulse Bomb (seen %v, peak %.3f)", seen, peak)
}
