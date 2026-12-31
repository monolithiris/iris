// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"math"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/models"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// fx4Instance is an instance of an empty graph in a body world, for asking the world's evaluators.
func fx4Instance(t *testing.T, w *driver.BodyWorld, body uint32) *runtime.Instance {
	t.Helper()
	empty, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: body, World: w, Registry: nodes.New(), Graphs: empty})
	inst, err := c.Create(empty.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	return inst
}

// Catches: STUConfigVarGetIndexInArray answered only by the mode world, so a hero's body world (Moira's Biotic
// Grasp 0F76 n165 asks it) read null; or an answer other than the first equal position, -1 for none.
func TestABodyWorldAnswersIndexOf(t *testing.T) {
	t.Parallel()
	w := driver.NewBodyWorld(0, 0, 7, nil)
	inst := fx4Instance(t, w, 7)
	list := expr.Config{"$": stuname.STUConfigVarArray, "m_configVars": []any{5, 3, 9, 3}}
	for _, tc := range []struct {
		want any
		at   int64
	}{{3, 1}, {9, 2}, {4, -1}} {
		cfg := expr.Config{"$": stuname.STUConfigVarGetIndexInArray, stuname.M_item: tc.want, stuname.M_array: list}
		if got := expr.Int(w.Native(cfg, inst)); int64(got) != tc.at {
			t.Errorf("index of %v = %v, want %d", tc.want, w.Native(cfg, inst), tc.at)
		}
	}
}

// Catches: STUConfigVarGetEntityVisualHardPointPosition left unanswered: it is the hard point
// of the entity's model as STUConfigVarGetEntityHardPointPosition answers it (poses it via as does; with no match
// HardPoint host the body's own model answers in its bind pose, clip 0).
func TestTheBodyHardPointIsAnswered(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	const body, hand = 7, guidname.HardPointHand
	w := driver.NewBodyWorld(0, 0, body, nil)
	w.Model, w.Animations = store.Bodies()[guidname.EntityWidowmaker].Model, models.New(store)
	w.Origin = &expr.Vec3{X: 10, Y: 2, Z: -4}
	w.Facing = &[2]int{0, 0}
	inst := fx4Instance(t, w, body)
	cfg := expr.Config{"$": stuname.STUConfigVarGetEntityVisualHardPointPosition, "m_hardPoint": map[string]any{"$": "STUConfigVarHardPoint", "m_hardPoint": "0x0DC0000000000055"}}
	got, ok := w.Fact(stuname.STUConfigVarGetEntityVisualHardPointPosition, body, cfg, inst)
	bind, _, _ := models.New(store).Node(w.Model, hand, 0)
	want := expr.Vec3{X: 10 + float64(bind[0]), Y: 2 + float64(bind[1]), Z: -4 + float64(bind[2])}
	if v, isVec := got.(expr.Vec3); !ok || !isVec || math.Abs(v.X-want.X) > 1e-6 || math.Abs(v.Y-want.Y) > 1e-6 || math.Abs(v.Z-want.Z) > 1e-6 {
		t.Fatalf("the body hard point is %v (%v), want %v", got, ok, want)
	}
}
