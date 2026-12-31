// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: Symmetra's Sentry Turret shooting an enemy while it still flies (user 2026-11-01: it may only target and damage
// enemies once fully deployed; run 20261101-150118 dealt 8.28 0.13 s before the turret touched down). The turret's controller
// 0x0191 holds the input hint n8 (ai.hint: bots.fire_input 0x23A, m_suspendAll false) from its start and aborts it by n28 only
// when the pawn's deploy fraction #639 >= 1 (0x157F: stick message 0x5D4 -> Wait n20 0.5 s -> ChaseVar n7); the engine
// pressed the pawn's fire (0x1590 n23, logical button 20) as soon as the engage state n4 held a foe within 10 m. Fails without
// AIEngine.Blocked.
func TestSymmetrasSentryTurretHoldsFireUntilDeployed(t *testing.T) {
	t.Parallel()
	var symmetra uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Symmetra" {
			symmetra = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", symmetra, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 5})
	look := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	before := healthOf(s, foe)
	press := look
	press.buttons = btnShift
	s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
	s.drive(0.75, actor{a, steady(look)}, actor{foe, steady(input{})})
	if turretOf(s) == nil {
		t.Fatalf("no turret 0.8 s after Symmetra's shift")
	}
	if lost := before - healthOf(s, foe); lost > 0 {
		t.Fatalf("the enemy lost %.2f in the 0.8 s after the shift, before the turret is deployed (want 0)", lost)
	}
	s.drive(3, actor{a, steady(look)}, actor{foe, steady(input{})})
	if lost := before - healthOf(s, foe); lost <= 0 {
		t.Fatalf("the enemy lost nothing 3.8 s after the shift: the deployed turret never fired")
	}
}
