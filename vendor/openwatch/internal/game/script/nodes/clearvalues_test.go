// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: STUStatescriptActionSetVars "Clear values" writing null (or nothing) for a pair without m_value. (slot 9) reads
// each value into a temporary that starts as Int 0, so such a pair writes Int 0. Runs every real node of the
// class; checks the instance-scope pairs without a value.
func TestClearValuesPairWithoutValueWritesIntZero(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	graphs, checked := 0, 0
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		ran := false
		for _, n := range g.Nodes {
			if n == nil || n.Class != stuname.STUStatescriptActionSetVars {
				continue
			}
			var cleared []expr.VarRef
			for _, item := range data.Lst(n.Fields[stuname.M_varValuePairs]) {
				pair, ok := item.(data.Object)
				if !ok || pair["m_value"] != nil {
					continue
				}
				if target, ok := expr.Lvalue(pair["m_out_Var"]); ok && target.Scope == expr.InstanceScope {
					cleared = append(cleared, target)
				}
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				t.Fatalf("graph %d: %v", index, err)
			}
			for _, target := range cleared {
				inst.Write(target, true, 7.5)
			}
			inst.RunNode(n, nil)
			for _, target := range cleared {
				got := inst.FindVar(target.Scope, target.ID, false)
				if got == nil {
					t.Fatalf("graph %d n%d: v%d gone", index, n.Pos, target.ID)
				}
				if v, isInt := got.Value().(int); !isInt || v != 0 {
					t.Fatalf("graph %d n%d: v%d = %#v, want Int 0", index, n.Pos, target.ID, got.Value())
				}
			}
			checked += len(cleared)
			ran = true
		}
		if ran {
			graphs++
		}
	}
	if graphs < 3 || checked == 0 {
		t.Fatalf("ran on %d graphs with %d valueless pairs, want >= 3 graphs and >= 1 pair", graphs, checked)
	}
	t.Logf("ran on %d graphs, %d valueless pairs", graphs, checked)
}
