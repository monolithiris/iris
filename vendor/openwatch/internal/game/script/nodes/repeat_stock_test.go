// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: STUStatescriptActionRepeat Repeat skipping its m_out_Var store when the node has no m_value or the value is unanswered. Stock
// Execute calls (m_out_Var, m_value) on every pass; that reads the value into a temporary preset to Int 0
// , so both cases write Int 0.
func TestRepeatStoreWithoutValueWritesIntZero(t *testing.T) {
	t.Parallel()
	const out, unset = 7101, 7102
	ref := expr.VarRef{Scope: expr.InstanceScope, ID: out}
	for name, fields := range map[string]expr.Config{
		"no m_value":         {stuname.M_count: intLit(2), "m_out_Var": dynVar(out)},
		"unanswered m_value": {stuname.M_count: intLit(2), "m_out_Var": dynVar(out), "m_value": dynVar(unset)},
	} {
		inst := arrayTestInstance(t)
		inst.Write(ref, true, 7.5)
		repeat(inst, &graph.Node{Class: stuname.STUStatescriptActionRepeat, Fields: fields}, nil)
		if v, ok := inst.FindVar(ref.Scope, ref.ID, true).Value().(int); !ok || v != 0 {
			t.Fatalf("%s: out = %#v, want Int 0", name, inst.FindVar(ref.Scope, ref.ID, true).Value())
		}
	}
}

// Catches cycleIndex departing from the client: an unanswered fail index
// (m_failIndex) must leave -1, and a count over 200 is refused by
// , so the fail index is written even when a candidate would pass. Also checks the real nodes carry m_condition
// (field +0x98), the name the handler reads.
func TestCycleIndexFollowsTheClientEdgeCases(t *testing.T) {
	t.Parallel()
	const index, unset = 7201, 7202
	ref := expr.VarRef{Scope: expr.InstanceScope, ID: index}
	always := expr.Config{"$": "STUConfigVarBool", "m_value": 1}
	never := expr.Config{"$": "STUConfigVarBool", "m_value": 0}
	cases := []struct {
		name   string
		fields expr.Config
		want   int
	}{
		{"unanswered fail", expr.Config{stuname.M_count: intLit(3), stuname.M_out_Index: dynVar(index), "m_condition": never, stuname.M_failIndex: dynVar(unset)}, -1},
		{"count over 200", expr.Config{stuname.M_count: intLit(201), stuname.M_out_Index: dynVar(index), "m_condition": always, stuname.M_failIndex: intLit(-5)}, -5},
		{"found skips fail", expr.Config{stuname.M_count: intLit(3), stuname.M_out_Index: dynVar(index), "m_condition": always, stuname.M_failIndex: intLit(-5)}, 2},
	}
	for _, c := range cases {
		inst := arrayTestInstance(t)
		inst.Write(ref, true, 1)
		cycleIndex(inst, &graph.Node{Class: stuname.STUStatescriptActionCycleIndex, Fields: c.fields}, nil)
		if got := expr.Int(inst.FindVar(ref.Scope, ref.ID, true).Value()); got != c.want {
			t.Fatalf("%s: index = %d, want %d", c.name, got, c.want)
		}
	}
	store := scripttest.Graphs(t)
	named := 0
	for _, i := range store.Indexes() {
		if g := store.Graph(i); g != nil {
			for _, n := range g.Nodes {
				if n != nil && n.Class == stuname.STUStatescriptActionCycleIndex && n.Fields["m_condition"] != nil {
					named++
				}
			}
		}
	}
	if named == 0 {
		t.Fatal("no " + stuname.STUStatescriptActionCycleIndex + " node carries m_condition: the handler reads the wrong name for field +0x98")
	}
}

// Catches STUStatescriptActionArrayAddDeep flattening a list value like ArrayAdd's base class: its add appends the value
// as one entry, and an unanswered value as Int 0; the base slot 15 walks the entries.
func TestArrayAddOneAddsAListAsOneEntry(t *testing.T) {
	t.Parallel()
	const list, src, unset = 7301, 7302, 7303
	ref := expr.VarRef{Scope: expr.InstanceScope, ID: list}
	inst := arrayTestInstance(t)
	inst.Write(ref, true, expr.Array{1})
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: src}, true, expr.Array{2, 3})
	arrayAdd(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayAddDeep, Fields: expr.Config{stuname.M_out_Array: dynVar(list), "m_value": dynVar(src)}}, nil)
	arrayAdd(inst, &graph.Node{Class: stuname.STUStatescriptActionArrayAddDeep, Fields: expr.Config{stuname.M_out_Array: dynVar(list), "m_value": dynVar(unset)}}, nil)
	got, _ := inst.FindVar(ref.Scope, ref.ID, true).Value().(expr.Array)
	if len(got) != 3 {
		t.Fatalf("list = %v, want [1 [2 3] 0]", got)
	}
	if inner, ok := got[1].(expr.Array); !ok || len(inner) != 2 {
		t.Fatalf("entry 1 = %#v, want the list [2 3]", got[1])
	}
	if v, ok := got[2].(int); !ok || v != 0 {
		t.Fatalf("entry 2 = %#v, want Int 0", got[2])
	}
}
