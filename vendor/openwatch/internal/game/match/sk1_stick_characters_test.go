// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// sentryThroughScene is Symmetra 30 m from her spawn on a floor (y = 1), an enemy ahead at ahead m, her shift pressed with
// the pitch; it answers the turret's place 2 s after the press (ok false when none stands) and the enemy's feet.
func sentryThroughScene(t *testing.T, ahead float64, pitch int) (at, feet [3]float64, ok bool) {
	t.Helper()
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
	s.placeFrom(foe, a, [3]float64{0, 0, ahead})
	look := input{pitch: pitch, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	press := look
	press.buttons = btnShift
	s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
	s.drive(2, actor{a, steady(look)}, actor{foe, steady(input{})})
	turret := turretOf(s)
	if turret == nil {
		return at, foe.Feet(), false
	}
	return [3]float64{turret.Position.X, turret.Position.Y, turret.Position.Z}, foe.Feet(), true
}

// Catches: Symmetra's Sentry Turret stopping on an enemy hero (user report 2026-11-01: it attached to enemy players; user fact:
// stock passes it through the enemy and it sticks to the world beyond). Its stick block (0x157E n30) leaves m_detachFromDeadEntities clear
// . Thrown with the enemy 2 m ahead, the arc meets his body
// first; the turret must stand on the floor (y = 1) beyond him. Fails without combat's passesCharacter: no turret stands.
func TestSymmetrasSentryTurretPassesThroughAnEnemy(t *testing.T) {
	t.Parallel()
	at, feet, ok := sentryThroughScene(t, 2, 1500)
	if !ok {
		t.Fatalf("no turret stands 2 s after the throw through the enemy at %v", feet)
	}
	if math.Abs(at[1]-1) > 0.1 || math.Hypot(at[0]-feet[0], at[2]-feet[2]) < 1 {
		t.Fatalf("the turret stands at %v, want on the floor (y = 1) beyond the enemy at %v", at, feet)
	}
}
