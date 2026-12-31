// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

type clearCtx struct {
	rayCtx
	feet  map[uint32]expr.Vec3
	casts int
}

func (c *clearCtx) EntityValid(entity uint32) bool   { _, ok := c.feet[entity]; return ok }
func (c *clearCtx) Position(entity uint32) expr.Vec3 { return c.feet[entity] }
func (c *clearCtx) RayDistance(from, to expr.Vec3, instigator uint32, filter data.Object) (float64, bool) {
	c.casts++
	return c.rayCtx.RayDistance(from, to, instigator, filter)
}

// Catches: STUConfigVarGetEntityProjectedPosition answering anything but the feet with neither point nor offset (Reinhardt's pin end
// 0x7D n1193 / n1197), moving by the offset or to the point, not stopping the cast branch (m_simpleCastProjection) where the world's ray
// stops, casting at the feet instead of the body, or answering for an entity the world does not hold.
func TestClearPlaceAnswersTheFeetWhereTheBodyStops(t *testing.T) {
	c := &clearCtx{rayCtx: rayCtx{listVars: newVars(map[int]expr.Value{5: expr.Entity{ID: 77}})},
		feet: map[uint32]expr.Vec3{77: {X: 1, Y: 2, Z: 3}}}
	pin := func(cast bool) expr.Config {
		return expr.Config{"$": expr.ClearPlaceClass, "m_simpleCastProjection": cast, "m_simulateGravity": 0, "m_entity": dynamic(5, 0)}
	}
	for _, cast := range []bool{true, false} {
		if got := expr.Evaluate(pin(cast), c); got != (expr.Vec3{X: 1, Y: 2, Z: 3}) {
			t.Fatalf("pin end (cast %v): %#v, want the feet", cast, got)
		}
	}
	if c.casts != 0 {
		t.Fatalf("no move cast %d times, want none", c.casts)
	}
	off := pin(false)
	off["m_displacementOffsetWS"] = vecLit(4, 0, 0)
	if got := expr.Evaluate(off, c); got != (expr.Vec3{X: 5, Y: 2, Z: 3}) {
		t.Fatalf("offset: %#v, want the feet moved by it", got)
	}
	at := pin(true)
	at["m_targetPosWS"] = vecLit(1, 2, 13)
	c.distance = 2.5
	got := expr.Evaluate(at, c)
	if got != (expr.Vec3{X: 1, Y: 2, Z: 5.5}) {
		t.Fatalf("cast: %#v, want the feet a quarter of the way", got)
	}
	if lift := scriptNamesLift(c); c.from != (expr.Vec3{X: 1, Y: 2 + lift, Z: 3}) || c.to.Z != 13 || c.instigator != 77 {
		t.Fatalf("cast %v -> %v by %d, want from the body (lift %v) to the goal by the entity", c.from, c.to, c.instigator, lift)
	}
	c.distance = 100
	if got := expr.Evaluate(at, c); got != (expr.Vec3{X: 1, Y: 2, Z: 13}) {
		t.Fatalf("clear cast: %#v, want the goal", got)
	}
	gone := pin(false)
	gone["m_entity"] = expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 6, "m_global": 0}
	if got := expr.Evaluate(gone, c); got != nil {
		t.Fatalf("no entity: %#v, want no value", got)
	}
}

func scriptNamesLift(c *clearCtx) float64 { return c.Names().SpawnLift() }
