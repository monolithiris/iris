// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"math"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches (nl9 census): Symmetra's teleporter graph 0x1571 n72 read STUConfigVarGetEntityVisualForwardVector of her own body as null (goldens kr/nepal,
// A0000201/A0000202). writes row 2 of the entity's model transform (matrix+0x20): with no pose
// the entity's transform, which has no view, so a body facing word 16384 (90 degrees) answers (1, 0, 0).
func TestTheModelForwardOfABodyIsItsFacingOnTheGround(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 5489, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	const body uint32 = 0x80000300
	w := driver.NewBodyWorld(0, 0, body, nil)
	w.Facing = &[2]int{16384, 0}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: body, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(5489), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	got, isVec := w.Native(expr.Config{"$": stuname.STUConfigVarGetEntityVisualForwardVector}, inst).(expr.Vec3)
	if !isVec || math.Abs(float64(got.X)-1) > 1e-4 || got.Y != 0 || math.Abs(float64(got.Z)) > 1e-4 {
		t.Fatalf(stuname.STUConfigVarGetEntityVisualForwardVector+" of a body facing word 16384: %v, want (1, 0, 0)", got)
	}
}
