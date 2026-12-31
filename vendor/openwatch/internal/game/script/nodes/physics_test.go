// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// physicsWorld keeps the blasts and shots the physics states hand it.
type physicsWorld struct {
	runtime.BaseWorld
	blasts []nodes.Explosion
	shots  []nodes.PropShot
}

func (w *physicsWorld) Explode(e nodes.Explosion) bool   { w.blasts = append(w.blasts, e); return true }
func (w *physicsWorld) ShootProps(s nodes.PropShot) bool { w.shots = append(w.shots, s); return true }

// A PhysicsExplosion hands the physics world its blast at its enter, its prop damage taken in place of the strength unless it is
// negative and cut to an integer, and again every round(1000 / m_hertz) ms while it is on; one whose prop
// damage is 0 breaks nothing but is handed for its push.
func TestAPhysicsExplosionBlastsAtItsEnterAndAtItsRate(t *testing.T) {
	t.Parallel()
	blast := func(propDamage float64) string {
		return stateNode(0, "STUStatescriptStatePhysicsExplosion", `, "m_position": `+vec3Cfg(1, 2, 3)+`, "m_radius": `+floatVar(2)+
			`, "m_magnitude": `+intVar(50)+`, "m_damageOverride": `+floatVar(propDamage)+`, "m_damageClass": `+intVar(1)+
			`, "m_hertz": `+intVar(20))
	}
	w := &physicsWorld{}
	c, inst := rigOn(t, w, []int{0}, blast(30.75))
	inst.State(0).Begin(0)
	if len(w.blasts) != 1 {
		t.Fatalf("%d blasts at the enter, want 1", len(w.blasts))
	}
	got := w.blasts[0]
	if got.Position.X != 1 || got.Position.Z != 3 || got.Radius != 2 || got.PropHealth() != 30 || got.Level != 1 {
		t.Fatalf("blast %+v (prop health %v)", got, got.PropHealth())
	}
	for f := 1; f <= 6; f++ { // 96 ms more: at 50 ms and at 100 ms of the clock
		c.RunFrame(f, nil)
	}
	if len(w.blasts) != 2 {
		t.Fatalf("%d blasts after 96 ms at 20 a second, want 2", len(w.blasts))
	}
	if (nodes.Explosion{Strength: -7.9, PropDamage: -1}).PropHealth() != 7 {
		t.Fatal("a negative prop damage takes the strength's size")
	}
	// s27: a prop damage of 0 breaks nothing but its strength still pushes the physics props (the quick melee's 0x43 n43), so it is
	// handed with prop health 0
	push := &physicsWorld{}
	_, inst = rigOn(t, push, []int{0}, blast(0))
	inst.State(0).Begin(0)
	if len(push.blasts) != 1 || push.blasts[0].PropHealth() != 0 || push.blasts[0].Strength != 50 {
		t.Fatalf("a prop damage of 0 with strength 50 handed %+v, want one blast of strength 50 and prop health 0", push.blasts)
	}
}

// A physics shot hands the physics world its ray from m_start to m_end, its damage the size of its impulse: the strength along
// the ray raised by m_lift, cut to an integer.
func TestAPhysicsShotHandsItsRayWithTheImpulsesSize(t *testing.T) {
	t.Parallel()
	shot := stateNode(0, "STUStatescriptStatePhysicsImpulseRay", `, "m_start": `+vec3Cfg(0, 0, 0)+`, "m_end": `+vec3Cfg(10, 0, 0)+
		`, "m_magnitude": `+floatVar(-30)+`, "m_lift": `+floatVar(0.75)+`, "m_damageClass": `+intVar(2))
	w := &physicsWorld{}
	_, inst := rigOn(t, w, []int{0}, shot)
	inst.State(0).Begin(0)
	if len(w.shots) != 1 {
		t.Fatalf("%d shots, want 1", len(w.shots))
	}
	if got := w.shots[0]; got.End.X != 10 || got.PropDamage() != 37 || got.Level != 2 { // 30 * |(1, 0.75, 0)| = 37.5
		t.Fatalf("shot %+v, damage %v", got, got.PropDamage())
	}
}
