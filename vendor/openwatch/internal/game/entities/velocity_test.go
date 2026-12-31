// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/stu/stuname"
)

// Catches: a moving made entity (a projectile's carrier, a teleporter moved by its graph) answering STUConfigVarGetEntitySurfaceVelocityVector with zero.
// Stock's writes component 1 +0x1d0 = (place now - place a step before) / step each scene step, and an attached
// entity copies its parent's; a still one reads zero (the teleporter's exit, lv9).
func TestAMovingMadeEntityAnswersItsStepVelocity(t *testing.T) {
	t.Parallel()
	b := newBench(t, entities.Config{FrameMS: 16})
	carrier, ok := b.set.MakeEntity(nodes.Making{Maker: body, Definition: plainDef, Position: expr.Vec3{X: 1, Y: 2, Z: 3}})
	if !ok {
		t.Fatal("carrier not made")
	}
	still, _ := b.set.MakeEntity(nodes.Making{Maker: body, Definition: plainDef, Position: expr.Vec3{X: 9}})
	rider, _ := b.set.MakeEntity(nodes.Making{Maker: body, Definition: plainDef, Parent: carrier, Position: expr.Vec3{X: 1, Y: 3, Z: 3}})
	b.set.Step(1)
	b.set.Move(carrier, expr.Vec3{X: 1.16, Y: 2, Z: 2.84}) // 0.16 m along +X and -Z in one 16 ms step
	b.set.Step(2)
	w := driver.NewBodyWorld(guidname.HeroTracer, 0, body, nil)
	w.Made = b.set
	want := expr.Vec3{X: expr.F32(0.16 / 0.016), Y: 0, Z: expr.F32(-0.16 / 0.016)}
	for _, c := range []struct {
		name   string
		entity uint32
		want   expr.Vec3
	}{{"carrier", carrier, want}, {"rider (its parent's)", rider, want}, {"still", still, expr.Vec3{}}} {
		got, ok := w.Fact(stuname.STUConfigVarGetEntitySurfaceVelocityVector, c.entity, expr.Config{"$": stuname.STUConfigVarGetEntitySurfaceVelocityVector}, nil)
		v, isVec := got.(expr.Vec3)
		if !ok || !isVec || !near(v, c.want) {
			t.Errorf("%s: "+stuname.STUConfigVarGetEntitySurfaceVelocityVector+" = %v (%v), want %v", c.name, got, ok, c.want)
		}
	}
	b.set.Step(3) // no move in this step: the carrier stops
	if v, _ := b.set.Velocity(carrier); !near(v, expr.Vec3{}) {
		t.Errorf("carrier after a still step: %v, want zero", v)
	}
}

func near(a, b expr.Vec3) bool {
	d := func(x, y float64) bool { return x-y < 1e-3 && y-x < 1e-3 }
	return d(a.X, b.X) && d(a.Y, b.Y) && d(a.Z, b.Z)
}
