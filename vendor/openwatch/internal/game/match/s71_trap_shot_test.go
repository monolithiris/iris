// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// aimFromEye is the s16 yaw and pitch from a player's eye (eyeOf: the body's own eye height, not a fixed 1.6 m) to a point.
func aimFromEye(p *Player, at [3]float64) (yaw, pitch int) {
	eye := eyeOf(p)
	dx, dy, dz := at[0]-eye[0], at[1]-eye[1], at[2]-eye[2]
	yaw = int(math.Atan2(dx, dz) * 65536 / (2 * math.Pi))
	pitch = int(-math.Atan2(dy, math.Hypot(dx, dz)) * 65536 / (2 * math.Pi))
	return yaw, pitch
}

// Catches (user 2026-11-08: "Junkrat trap can not be shot, does not take damage when shooting it on floor"): Junkrat's Steel Trap
// 0x103A lands on the floor with 100 health (graph 0033) and an enemy fires at it from 8 m for two seconds, a hitscan hero and
// two projectile heroes (shuriken, sonic: a projectile that flies from the eye along the aim). The trap must take the hits
// (a made target: its model's hit volume, combat's pets) and die at 0. Aimed from the true eye: the scene's toward() takes
// the eye 1.6 m up, a Genji's is 0.4 m lower, so its line ran into the floor 0.25 m short of the trap.
func TestAnEnemyShootsALandedSteelTrapDown(t *testing.T) {
	t.Parallel()
	for _, hero := range []string{"Soldier: 76", "Genji", "Lúcio"} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			s, a, foe, made := deployedScene(t, "Junkrat", hero, btnAbility2, false, 0x103A)
			if made == nil {
				t.Fatalf("no trap stands after the throw")
			}
			at := [3]float64{made.Position.X, made.Position.Y + 0.2, made.Position.Z}
			here := a.mover.Position
			s.placeFrom(foe, a, [3]float64{at[0] + 8 - here[0], 0, at[2] - here[2]})
			host := madeHost{s.a.m}
			before, ok := host.Health(made.ID)
			if !ok {
				t.Fatalf("the trap %d has no health", made.ID)
			}
			yaw, pitch := aimFromEye(foe, at)
			s.drive(2, actor{a, steady(input{})}, actor{foe, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})})
			after, _ := host.Health(made.ID)
			if !made.Died() && !made.Gone() {
				t.Fatalf("two seconds of %s's fire at the trap from 8 m left it standing (%v -> %v)", hero, before, after)
			}
		})
	}
}
