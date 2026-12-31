// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// rayActionWorld casts a state's ray and keeps the queries.
type rayActionWorld struct {
	runtime.BaseWorld
	queries []RayQuery
	answer  RayResult
}

func (w *rayActionWorld) CastRay(q RayQuery) RayResult {
	w.queries = append(w.queries, q)
	return w.answer
}

// Catches the RayCast action casting the map only: the client hands m_castRadius and m_ignoreEntities to the
// state's cast and writes the hit entity (+0xe0) when it hit.
func TestRayCastActionCastsAsTheState(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	w := &rayActionWorld{answer: RayResult{Ran: true, Hit: true, Entity: 0xA0000200, Point: expr.Vec3{Z: 3}, Normal: expr.Vec3{Z: -1}}}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0xA0000100, World: w, Registry: New(), Graphs: store})
	inst, err := c.Create(store.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 7301}, true, expr.Vec3{})
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 7302}, true, expr.Vec3{Z: 1})
	rayCast(inst, &graph.Node{Class: stuname.STUStatescriptActionSingleRaycast, Fields: expr.Config{
		"m_startPosWS": dynVar(7301), "m_dirWS": dynVar(7302), "m_castLength": intLit(4), "m_castRadius": intLit(1),
		"m_out_hitSomething": dynVar(7310), "m_out_hitEntity": dynVar(7311),
	}}, nil)
	if len(w.queries) != 1 || w.queries[0].Radius != 1 || w.queries[0].End != (expr.Vec3{Z: 4}) {
		t.Fatalf("queries %+v, want one of radius 1 to (0 0 4)", w.queries)
	}
	if got := inst.FindVar(expr.InstanceScope, 7311, true).Value(); !expr.Same(got, expr.Entity{ID: 0xA0000200}) {
		t.Fatalf("hit entity %v, want A0000200", got)
	}
}
