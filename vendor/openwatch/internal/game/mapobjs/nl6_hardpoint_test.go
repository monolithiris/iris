// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

type nl6HardPointHost struct{ Host }

func (nl6HardPointHost) HardPoint(entity uint32, node uint64) ([3]float64, bool) {
	return [3]float64{4, 5, 6}, entity == 0xA0000101 && node == guidname.HardPoint29
}

// Catches (nl6 e2e census): STUConfigVarGetEntityHardPointPosition read null in map objects' graphs (0C55 of the players' bodies, 0C2C of the objects it
// carries): the class's own evaluator answers in any graph, so the object's world asks its host.
func TestAMapObjectWorldAnswersAHardPoint(t *testing.T) {
	t.Parallel()
	empty, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	w := &world{r: &Runner{host: nl6HardPointHost{}}}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0x8000002A, World: w, Registry: nodes.New(), Graphs: empty})
	inst, err := c.Create(empty.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	cfg := expr.Config{"$": stuname.STUConfigVarGetEntityHardPointPosition, "m_entity": expr.Entity{ID: 0xA0000101},
		"m_hardPoint": map[string]any{"$": "STUConfigVarHardPoint", "m_hardPoint": "0x0DC0000000000029"}}
	if v := w.Native(cfg, inst); v != (expr.Vec3{X: 4, Y: 5, Z: 6}) {
		t.Errorf("hard point of a body = %v, want (4, 5, 6)", v)
	}
}
