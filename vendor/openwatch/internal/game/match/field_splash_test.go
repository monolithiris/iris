// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// An enemy explosion beside a made entity that has health (Baptiste's Immortality Field, 0x29A9) hurts it by the splash at
// its distance, as it hurts a body: Soldier: 76's Helix Rocket on the floor 1 m from the field takes some of its health.
// Catches: a blast that met only bodies and the first barrier in a body's sight, so Sticky Bombs and rockets beside the
// field never touched it.
func TestAnEnemyBlastBesideTheImmortalityFieldHurtsIt(t *testing.T) {
	t.Parallel()
	x := s73New(t, "Baptiste", false)
	x.play(0.05, input{buttons: btnAbility2, pitch: 4000})
	x.idle(1.2)
	for _, e := range x.madeAll() {
		if e.Definition&0xFFFF != 0x29A9 || e.Gone() {
			continue
		}
		v := x.a.m.combat.Vitals(e.ID)
		if v == nil {
			t.Fatal("the field has no vitals")
		}
		before := v.Now
		dx, dz := x.foe.mover.Position[0]-e.Position.X, x.foe.mover.Position[2]-e.Position.Z
		n := max(1e-6, (dx*dx + dz*dz))
		scale := 1 / math.Sqrt(n)
		at := [3]float64{e.Position.X - dz*scale, x.foe.mover.Position[1], e.Position.Z + dx*scale} // the floor 1 m from it, across the foe's line
		yaw, pitch := aimFromEye(x.foe, at)
		for range 6 {
			x.drive(0.016, actor{x.me, steady(input{})}, actor{x.ally, steady(input{})},
				actor{x.foe, steady(input{buttons: btnSecondary, held: true, yaw: yaw, pitch: pitch})})
			x.s73Ack()
		}
		for range 60 {
			x.drive(0.016, actor{x.me, steady(input{})}, actor{x.ally, steady(input{})}, actor{x.foe, steady(input{yaw: yaw, pitch: pitch})})
			x.s73Ack()
		}
		after := v.Now
		t.Logf("field pools %v -> %v", before, after)
		if after[0]+after[1]+after[2] >= before[0]+before[1]+before[2] {
			t.Fatalf("a Helix Rocket 1 m from the field left it at %v", after)
		}
		return
	}
	t.Fatal("no field")
}
