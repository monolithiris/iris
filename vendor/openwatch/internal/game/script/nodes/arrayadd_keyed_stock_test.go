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

// Catches ArrayAdd (STUStatescriptActionArrayAdd) adding a keyed value as one element: the client's base add walks the value's
// {key, value} entries, overwrites the entry with a set, equal key and appends the rest with their
// keys; an int key is not a set key, so it appends.
func TestArrayAddUpsertsKeyedEntries(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0xA0000100, World: &runtime.BaseWorld{}, Registry: New(), Graphs: store})
	inst, err := c.Create(store.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	a, b := expr.Entity{ID: 0xA0000200}, expr.Entity{ID: 0xA0000300}
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 7401}, true, expr.Map{Items: []expr.MapItem{{Key: a, Value: 1}, {Key: 5, Value: 2}}})
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 7402}, true, expr.Map{Items: []expr.MapItem{{Key: a, Value: 9}, {Key: b, Value: 3}, {Key: 5, Value: 4}}})
	arrayAdd(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayAdd, Fields: expr.Config{stuname.M_out_Array: dynVar(7401), "m_value": dynVar(7402)}}, nil)
	got, ok := inst.FindVar(expr.InstanceScope, 7401, true).Value().(expr.Map)
	want := []expr.MapItem{{Key: a, Value: 9}, {Key: 5, Value: 2}, {Key: b, Value: 3}, {Key: 5, Value: 4}}
	if !ok || len(got.Items) != len(want) {
		t.Fatalf("list %#v, want %v", inst.FindVar(expr.InstanceScope, 7401, true).Value(), want)
	}
	for i := range want {
		if !expr.Same(got.Items[i].Key, want[i].Key) || !expr.Equal(got.Items[i].Value, want[i].Value) {
			t.Fatalf("entry %d %v, want %v (all %v)", i, got.Items[i], want[i], got.Items)
		}
	}
}
