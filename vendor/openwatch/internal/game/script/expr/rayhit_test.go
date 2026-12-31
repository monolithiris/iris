// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: STUConfigVarGetPositionViaRayCast answering anything but the point the world's ray stops at (the end point when nothing
// stops it), casting from unheld points, losing the instigator or the filter, or answering where no world casts.
func TestRayHitAnswersWhereTheRayStops(t *testing.T) {
	cfg := expr.Config{"$": expr.RayHitClass, "m_startPos": vecLit(1, 2, 3), "m_endPos": vecLit(1, 12, 3),
		"m_instigator": dynamic(5, 0), "m_filter": expr.Config{"$": "STUConfigVarFilter"}}
	c := &rayCtx{listVars: newVars(map[int]expr.Value{5: expr.Entity{ID: 77}}), distance: 2.5}
	if got := expr.Evaluate(cfg, c); got != (expr.Vec3{X: 1, Y: 4.5, Z: 3}) {
		t.Fatalf("hit: %#v, want the point 2.5 up the ray", got)
	}
	if c.instigator != 77 || c.filter == nil || c.to != (expr.Vec3{X: 1, Y: 12, Z: 3}) {
		t.Fatalf("cast %v -> %v by %d filter %v", c.from, c.to, c.instigator, c.filter)
	}
	c.distance = 10
	if got := expr.Evaluate(cfg, c); got != (expr.Vec3{X: 1, Y: 12, Z: 3}) {
		t.Fatalf("clear: %#v, want the end", got)
	}
	far := expr.Config{"$": expr.RayHitClass, "m_startPos": vecLit(0, 0, -3000), "m_endPos": vecLit(0, 0, 3000)}
	c.distance = 1e9
	if got := expr.Evaluate(far, c); got != (expr.Vec3{Z: 2000}) {
		t.Fatalf("held: %#v, want the end held at 2000", got)
	}
	if got := expr.Evaluate(cfg, newVars(nil)); got != nil {
		t.Fatalf("no world: %#v, want nothing", got)
	}
}
