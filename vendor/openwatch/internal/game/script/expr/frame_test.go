// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
)

// framerCtx is a class context that knows the frame of one entity, its owner.
type framerCtx struct {
	*classCtx
	frame expr.Frame
}

func (c framerCtx) EntityFrame(entity uint32) (expr.Frame, bool) { return c.frame, entity == 77 }

// Catches: STUConfigVarGetPositionRelativeToEntity other than the world point in the entity's space (its frame inverted, moved), the
// point (0, 0, 1) for none, or a value for an entity with no frame.
func TestWorldToLocalIsThePointInTheEntitysSpace(t *testing.T) {
	t.Parallel()
	vec := func(x, y, z float64) map[string]any {
		return map[string]any{"$": "STUConfigVarVec3", "m_value": map[string]any{"x": x, "y": y, "z": z}}
	}
	self := map[string]any{"$": "STUConfigVarGetOwner"}
	base := newClassCtx()
	base.owner = expr.Entity{ID: 77}
	ctx := framerCtx{base, expr.YawFrame(expr.Vec3{X: 10, Y: 0, Z: 5}, math.Pi/2)} // forward +X
	near := func(a, b expr.Vec3) bool {
		return math.Abs(a.X-b.X) < 1e-5 && math.Abs(a.Y-b.Y) < 1e-5 && math.Abs(a.Z-b.Z) < 1e-5
	}
	got, ok := expr.Evaluate(expr.Config{"$": expr.WorldToLocalClass, "m_vec": vec(12, 1, 5), "m_entity": self}, ctx).(expr.Vec3)
	if !ok || !near(got, expr.Vec3{Y: 1, Z: 2}) {
		t.Errorf("a point 2 ahead and 1 up: %#v, want (0, 1, 2)", got)
	}
	got, ok = expr.Evaluate(expr.Config{"$": expr.WorldToLocalClass, "m_entity": self}, ctx).(expr.Vec3)
	if !ok || !near(got, ctx.frame.ToLocal(expr.Vec3{Z: 1})) {
		t.Errorf("no point: %#v, want (0, 0, 1) in the entity's space", got)
	}
	if v := expr.Evaluate(expr.Config{"$": expr.WorldToLocalClass, "m_vec": vec(1, 2, 3)}, ctx); v != nil {
		t.Errorf("no entity: %#v, want no value", v)
	}
}
