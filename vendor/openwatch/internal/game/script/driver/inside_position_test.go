// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// Catches: STUConfigVarIsPointInArea read its position m_point only as a vector, so an entity there (Mercy's 0xCA n660 passes her own,
// STUConfigVarGetOwner) was the origin. The client's takes an entity value as the entity's position (context vt+0xF0), a
// vector as itself.
func TestInsideTakesAnEntityPositionAsTheEntitysPlace(t *testing.T) {
	t.Parallel()
	const body uint32 = 0x80000300
	room := []graph.Box{{Rotation: [4]float64{0, 0, 0, 1}, Centre: [3]float64{10, 0, 0}, Half: [3]float64{1, 1, 1}}}
	inside := func(origin expr.Vec3, at any) any {
		w := driver.NewBodyWorld(0, 0, body, nil)
		w.Origin = &origin
		w.Volume = func(uint32) []graph.Box { return room }
		inst := fx4Instance(t, w, body)
		return w.Native(expr.Config{"$": driver.InsideClass, "m_entity": expr.Config{"$": "STUConfigVarGetOwner"}, "m_point": at}, inst)
	}
	owner := expr.Config{"$": "STUConfigVarGetOwner"}
	if v := inside(expr.Vec3{X: 10.5}, owner); v != true {
		t.Errorf("the body standing in the room = %v, want true", v)
	}
	if v := inside(expr.Vec3{X: 3}, owner); v != false {
		t.Errorf("the body outside the room = %v, want false", v)
	}
	vec := func(x float64) data.Object {
		return data.Object{"$": "STUConfigVarVec3", "m_value": data.Object{"X": x, "Y": 0.0, "Z": 0.0}}
	}
	if v := inside(expr.Vec3{}, vec(9.5)); v != true {
		t.Errorf("a vector in the room = %v, want true", v)
	}
	if v := inside(expr.Vec3{X: 10}, vec(0)); v != false {
		t.Errorf("a vector outside the room = %v, want false", v)
	}
}
