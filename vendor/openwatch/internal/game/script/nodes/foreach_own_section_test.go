// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// A ForEach state begun in its own section follows its m_doByProxyPlug there and none of its base plugs: the family's begin
// follows the plug and clears the state's flag 0x4000, and without that flag the state's begin follows no
// m_onBeginPlug nor m_subgraphPlug and tries no transition, and its end follows no end plug (
// ). Create HUD Text 0x1D8A n10 (a ForEachTarget, uid 36) and Repair Pack 0xEDD n77 (a ForEachIndex) link their own
// abort plug from their m_onBeginPlug: in their own section they stay on, and 0x1D8A's n19 (the action done) does not run.
func TestAForEachStateInItsOwnSectionFollowsNoBasePlug(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	for _, tc := range []struct {
		graph int
		class string
		uid   int
	}{
		{0x1D8A, "STUStatescriptStateForEachTarget", 36},
		{0xEDD, "STUStatescriptStateForEachIndex", -1},
	} {
		g := store.Graph(tc.graph)
		if g == nil {
			t.Fatalf("graph %X is not in the data", tc.graph)
		}
		var foreach *graph.Node
		for _, n := range g.Nodes {
			if n.Class == tc.class && (tc.uid < 0 || n.UID == tc.uid) && selfAborting(n) {
				foreach = n
				break
			}
		}
		if foreach == nil {
			t.Fatalf("graph %X has no %s that aborts itself from its begin", tc.graph, tc.class)
		}
		c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(),
			Graphs: store})
		section := runtime.SectionOfPlug(foreach.Field("m_doByProxyPlug"))
		child, err := c.CreateSection(g, section, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		c.RunFrame(0, nil)
		state := child.NodeState(foreach)
		state.Begin(0)
		c.RunFrame(1, nil)
		if !state.Active {
			t.Errorf("graph %X n%d: the state in its own section %d ended (its m_onBeginPlug was followed)", tc.graph, foreach.Pos, section)
		}
		if child.Finished {
			t.Errorf("graph %X n%d: its m_onBeginPlug's action done ran in its own section", tc.graph, foreach.Pos)
		}
	}
}

// selfAborting reports whether a node's m_onBeginPlug links its own m_abortPlug.
func selfAborting(n *graph.Node) bool {
	for _, link := range n.Links("m_onBeginPlug") {
		if link.Pos == n.Pos && link.Input == "m_abortPlug" {
			return true
		}
	}
	return false
}
