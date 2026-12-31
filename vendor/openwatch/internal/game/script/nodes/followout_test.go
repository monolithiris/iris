// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: the follow-out-only actions (STUStatescriptActionNoOp, STUStatescriptActionDebugText) unregistered (each graph using them warned and was counted
// uncovered), and the classes no longer present in three or more real graphs with an m_outPlug to follow.
func TestFollowOutOnlyActionsOnRealGraphs(t *testing.T) {
	r := nodes.New()
	have := map[string]bool{}
	for _, c := range r.Classes() {
		have[c] = true
	}
	store := scripttest.Graphs(t)
	for _, class := range []string{stuname.STUStatescriptActionNoOp, stuname.STUStatescriptActionDebugText} {
		if !have[class] {
			t.Fatalf("%s not registered", class)
		}
		graphs := map[int]bool{}
		for _, b := range store.Bodies() {
			for _, g := range b.Graphs {
				gr := store.Graph(g.Graph)
				if gr == nil {
					continue
				}
				for _, n := range gr.Nodes {
					if n != nil && n.Class == class {
						if _, ok := n.Fields["m_outPlug"]; ok {
							graphs[g.Graph] = true
						}
					}
				}
			}
		}
		if len(graphs) < 3 {
			t.Fatalf("%s: %d hero graphs with an out plug, want >= 3", class, len(graphs))
		}
	}
}
