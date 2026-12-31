// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

type rayCtx struct {
	listVars
	from, to   expr.Vec3
	instigator uint32
	filter     data.Object
	distance   float64
}

func (r *rayCtx) RayDistance(from, to expr.Vec3, instigator uint32, filter data.Object) (float64, bool) {
	r.from, r.to, r.instigator, r.filter = from, to, instigator, filter
	return r.distance, true
}

func vecLit(x, y, z float64) expr.Config {
	return expr.Config{"$": "STUConfigVarVec3", "m_value": expr.Config{"x": x, "y": y, "z": z}}
}

// Catches: STUConfigVarGetDistanceViaRayCast casting from unheld points (each axis within [-2000, 2000]), losing the instigator or the
// filter, answering a float64 that is no f32, a tiny distance that is not 0, or answering where no world casts.
func TestRayDistanceHoldsItsPointsAndAnswersTheWorldsLength(t *testing.T) {
	filter := expr.Config{"$": "STUConfigVarFilter"}
	cfg := expr.Config{"$": expr.RayDistanceClass, "m_startPos": vecLit(1, 2, -3000), "m_endPos": vecLit(2500, 2, 3),
		"m_instigator": dynamic(5, 0), "m_filter": filter}
	c := &rayCtx{listVars: newVars(map[int]expr.Value{5: expr.Entity{ID: 77}}), distance: 0.1}
	got := expr.Evaluate(cfg, c)
	if got != float64(float32(0.1)) {
		t.Fatalf("distance %#v, want f32 0.1", got)
	}
	if c.from != (expr.Vec3{X: 1, Y: 2, Z: -2000}) || c.to != (expr.Vec3{X: 2000, Y: 2, Z: 3}) {
		t.Fatalf("cast %v -> %v, want the points held within 2000", c.from, c.to)
	}
	if c.instigator != 77 || c.filter == nil {
		t.Fatalf("instigator %d filter %v, want 77 and the filter", c.instigator, c.filter)
	}
	c.distance = math.Sqrt(1e-37)
	if got := expr.Evaluate(cfg, c); got != 0.0 {
		t.Fatalf("tiny distance %#v, want 0", got)
	}
	if got := expr.Evaluate(cfg, newVars(nil)); got != nil {
		t.Fatalf("no world: %#v, want nothing", got)
	}
}
