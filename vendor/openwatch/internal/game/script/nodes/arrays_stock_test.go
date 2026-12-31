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

func arrayTestInstance(t *testing.T) *runtime.Instance {
	t.Helper()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 0xA0000100, World: &runtime.BaseWorld{}, Registry: New(), Graphs: store})
	inst, err := c.Create(store.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	return inst
}

func dynVar(id int) expr.Config { return expr.Config{"$": "STUConfigVarDynamic", "m_identifier": id} }

func intLit(v int) expr.Config { return expr.Config{"$": "STUConfigVarInt", "m_value": v} }

// Catches the array actions departing from the client (ArrayAdd, ArrayRemove, var lookup
// (slot, 0xc)): a scalar in the list variable kept as a one-element list instead of dropped, an unanswered m_index
// (an unset variable) read as 0 instead of -1, and an ArrayAdd with no m_value adding a null.
func TestArrayActionsFollowTheClientEdgeCases(t *testing.T) {
	t.Parallel()
	const list, unset = 7001, 7002
	ref := expr.VarRef{Scope: expr.InstanceScope, ID: list}
	read := func(inst *runtime.Instance) expr.Value { return inst.FindVar(ref.Scope, ref.ID, true).Value() }

	// a scalar in the variable is dropped: adding 5 leaves [5], not [9 5]
	inst := arrayTestInstance(t)
	inst.Write(ref, true, 9)
	arrayAdd(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayAdd, Fields: expr.Config{stuname.M_out_Array: dynVar(list), "m_value": intLit(5)}}, nil)
	if got, ok := read(inst).(expr.Array); !ok || len(got) != 1 || expr.Int(got[0]) != 5 {
		t.Fatalf("ArrayAdd over a scalar: %v, want [5]", read(inst))
	}

	// an unanswered index appends (-1), it does not insert at 0
	inst.Write(ref, true, expr.Array{1, 2})
	arrayAdd(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayAdd, Fields: expr.Config{stuname.M_out_Array: dynVar(list), "m_value": intLit(5), "m_index": dynVar(unset)}}, nil)
	if got, _ := read(inst).(expr.Array); len(got) != 3 || expr.Int(got[2]) != 5 {
		t.Fatalf("ArrayAdd at an unanswered index: %v, want [1 2 5]", read(inst))
	}

	// no m_value: nothing is added
	arrayAdd(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayAdd, Fields: expr.Config{stuname.M_out_Array: dynVar(list)}}, nil)
	if got, _ := read(inst).(expr.Array); len(got) != 3 {
		t.Fatalf("ArrayAdd without m_value: %v, want [1 2 5]", read(inst))
	}

	// an unanswered index removes by value, not entry 0
	arrayRemove(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayRemove, Fields: expr.Config{stuname.M_out_Array: dynVar(list), "m_value": intLit(5), "m_index": dynVar(unset)}}, nil)
	if got, _ := read(inst).(expr.Array); len(got) != 2 || expr.Int(got[0]) != 1 {
		t.Fatalf("ArrayRemove at an unanswered index: %v, want [1 2]", read(inst))
	}

	// a scalar in the variable is an empty list for ArrayRemove too
	inst.Write(ref, true, 5)
	arrayRemove(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayRemove, Fields: expr.Config{stuname.M_out_Array: dynVar(list), "m_index": intLit(0)}}, nil)
	if got, ok := read(inst).(expr.Array); !ok || len(got) != 0 {
		t.Fatalf("ArrayRemove over a scalar: %v, want []", read(inst))
	}
}

// Catches ArrayRemove and ArrayAdd reading a list variable's m_value by value (its first element) instead of walking every
// entry: the ball graph 0x1203's
// n170-n171 (#1184 = #468, then #1184 -= #1182) must leave only the entities #468 gained.
func TestArrayActionsWalkAListVariablesEntries(t *testing.T) {
	t.Parallel()
	const now, before, gained = 7101, 7102, 7103
	inst := arrayTestInstance(t)
	at := func(id int) expr.VarRef { return expr.VarRef{Scope: expr.InstanceScope, ID: id} }
	inst.Write(at(now), true, expr.Array{1, 2, 3})
	inst.Write(at(before), true, expr.Array{1, 2})
	inst.Write(at(gained), true, expr.Array{1, 2, 3})
	arrayRemove(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayRemove, Fields: expr.Config{stuname.M_out_Array: dynVar(gained), "m_value": dynVar(before)}}, nil)
	if got, _ := inst.FindVar(expr.InstanceScope, gained, true).Value().(expr.Array); len(got) != 1 || expr.Int(got[0]) != 3 {
		t.Fatalf("[1 2 3] less the list [1 2]: %v, want [3]", inst.FindVar(expr.InstanceScope, gained, true).Value())
	}
	arrayAdd(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayAdd, Fields: expr.Config{stuname.M_out_Array: dynVar(gained), "m_value": dynVar(before)}}, nil)
	if got, _ := inst.FindVar(expr.InstanceScope, gained, true).Value().(expr.Array); len(got) != 3 {
		t.Fatalf("[3] plus the list [1 2]: %v, want three entries", inst.FindVar(expr.InstanceScope, gained, true).Value())
	}
}

// Catches ArrayRemove ignoring m_key (: the first entry whose key equals the answered key goes, nothing else is
// read) and STUStatescriptCondition_ArrayContains not walking a map's entries.
func TestArrayRemoveAndContainsFollowTheClientKeys(t *testing.T) {
	t.Parallel()
	const m, unset = 7201, 7202
	ref := expr.VarRef{Scope: expr.InstanceScope, ID: m}
	inst := arrayTestInstance(t)
	two := expr.Map{Items: []expr.MapItem{{Key: 1, Value: 10}, {Key: 2, Value: 20}}}
	inst.Write(ref, true, two)
	arrayRemove(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayRemove, Fields: expr.Config{stuname.M_out_Array: dynVar(m), "m_key": dynVar(unset), "m_value": intLit(10)}}, nil)
	if got, ok := inst.FindVar(ref.Scope, ref.ID, true).Value().(expr.Map); !ok || len(got.Items) != 2 {
		t.Fatalf("ArrayRemove with an unanswered m_key: %v, want the map unchanged", inst.FindVar(ref.Scope, ref.ID, true).Value())
	}
	// an int key is no set key: nothing goes
	arrayRemove(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayRemove, Fields: expr.Config{stuname.M_out_Array: dynVar(m), "m_key": intLit(1)}}, nil)
	if got, ok := inst.FindVar(ref.Scope, ref.ID, true).Value().(expr.Map); !ok || len(got.Items) != 2 {
		t.Fatalf("ArrayRemove of int key 1: %v, want the map unchanged", inst.FindVar(ref.Scope, ref.ID, true).Value())
	}
	const ekey = 7203
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: ekey}, true, expr.Entity{ID: 0xA0000200})
	inst.Write(ref, true, expr.Map{Items: []expr.MapItem{{Key: expr.Entity{ID: 0xA0000200}, Value: 10}, {Key: 2, Value: 20}}})
	arrayRemove(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayRemove, Fields: expr.Config{stuname.M_out_Array: dynVar(m), "m_key": dynVar(ekey)}}, nil)
	got, ok := inst.FindVar(ref.Scope, ref.ID, true).Value().(expr.Map)
	if !ok || len(got.Items) != 1 || expr.Int(got.Items[0].Key) != 2 {
		t.Fatalf("ArrayRemove of an entity key: %v, want map {2: 20}", inst.FindVar(ref.Scope, ref.ID, true).Value())
	}
	if !contains(inst, &graph.Node{Class: stuname.STUStatescriptCondition_ArrayContains, Fields: expr.Config{stuname.M_array: dynVar(m), "m_value": intLit(20)}}, nil) {
		t.Fatal(stuname.STUStatescriptCondition_ArrayContains + " for value 20 of a map is false, want true")
	}
	if !contains(inst, &graph.Node{Class: stuname.STUStatescriptCondition_ArrayContains, Fields: expr.Config{stuname.M_array: dynVar(m), "m_key": intLit(2)}}, nil) {
		t.Fatal(stuname.STUStatescriptCondition_ArrayContains + " for key 2 of a map is false, want true")
	}
	if contains(inst, &graph.Node{Class: stuname.STUStatescriptCondition_ArrayContains, Fields: expr.Config{stuname.M_array: dynVar(m), "m_key": intLit(2), "m_value": intLit(10)}}, nil) {
		t.Fatal(stuname.STUStatescriptCondition_ArrayContains + " for key 2 with value 10 is true, want false (both must match one entry)")
	}
}
