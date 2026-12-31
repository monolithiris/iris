// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: "Show a skin" STUStatescriptStatePreloadPackages never following m_onPreloadCompletePlug (the server ran it as a plain node). Stock slot 14
// follows m_onPreloadCompletePlug and m_preloadedSubgraph once its loads are resident, which on the server is its first update, in the frame after the begin.
// Every real node whose m_onPreloadCompletePlug links a server-side "Set a value" (not of an expression): that value is written by the end
// of the begin's update.
func TestShowASkinFollowsItsPlugsOnTheFirstUpdate(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	checked := 0
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.Class != "STUStatescriptStatePreloadPackages" || n.ClientOnly {
				continue
			}
			plug, ok := n.Field("m_onPreloadCompletePlug").(data.Object)
			if !ok {
				continue
			}
			var set *expr.VarRef
			for _, link := range graph.LinksOf(plug) {
				target := g.Node(link.Pos)
				if target == nil || target.ClientOnly || target.Class != "STUStatescriptActionSetVar" {
					continue
				}
				if value, ok := target.Field("m_value").(data.Object); ok && value["$"] == "STUConfigVarExpressionTyped" {
					continue // an expression of the entity's skin data, which the bare test world does not answer
				}
				if ref, ok := expr.Lvalue(target.Field("m_out_Var")); ok && ref.Scope == expr.InstanceScope {
					set = &ref
					break
				}
			}
			if set == nil {
				continue
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				t.Fatalf("graph %04X: %v", index, err)
			}
			inst.Update() // the graph's own entries first, which may begin the node
			state := inst.NodeState(n)
			if state.Active {
				state.End(false)
			}
			inst.Write(*set, true, 12345.5)
			c.Now += 33    // a later frame
			state.Begin(0) // a state begun in a frame first updates in the next one (runtime.State.Begin)
			if !state.Active {
				continue
			}
			c.Now += 33
			inst.Update()
			got := inst.FindVar(set.Scope, set.ID, false)
			if got == nil || got.Value() == 12345.5 {
				t.Errorf("graph %04X n%d: v%d not written by m_onPreloadCompletePlug's Set a value (%v)", index, n.Pos, set.ID, got)
			}
			checked++
		}
	}
	if checked < 3 {
		t.Fatalf("checked %d nodes, want >= 3", checked)
	}
	t.Logf("checked %d nodes", checked)
}
