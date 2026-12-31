// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

type nl6Facts struct {
	Facts
	at expr.Vec3
}

func (f nl6Facts) HardPoint(entity uint32, node uint64) (expr.Vec3, bool) {
	return f.at, entity == 0xA004000E && node == guidname.HardPointTarget
}

// Catches (nl6 e2e census): STUConfigVarGetEntityHardPointPosition (a hard point of an entity's model, the class's own evaluator
// ) read null in Lucioball's mode graph 0F9D of the players' bodies (A004000E): the mode's world now asks the host.
func TestTheModeWorldAnswersAHardPoint(t *testing.T) {
	t.Parallel()
	empty, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	w := &World{dir: &directory{facts: nl6Facts{at: expr.Vec3{X: 1, Y: 2, Z: 3}}}}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0xD0000010, World: w, Registry: nodes.New(), Graphs: empty})
	inst, err := c.Create(empty.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	cfg := expr.Config{"$": classHardPoint, "m_hardPoint": map[string]any{"$": "STUConfigVarHardPoint", "m_hardPoint": "0x0DC0000000000001"}}
	if v, ok := w.Fact(classHardPoint, 0xA004000E, cfg, inst); !ok || v != (expr.Vec3{X: 1, Y: 2, Z: 3}) {
		t.Errorf("hard point of a body = %v %v, want (1, 2, 3)", v, ok)
	}
	if _, ok := w.Fact(classHardPoint, 0xA0040099, cfg, inst); ok {
		t.Error("hard point of an entity the host does not place answered, want no write")
	}
}
