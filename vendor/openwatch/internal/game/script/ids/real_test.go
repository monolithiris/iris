// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package ids_test

import (
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/ids"
	"openwatch/internal/game/script/scripttest"
)

// This test fails when an identifier of the table (a variable, a parameter, a message or an asset) is no longer in the install's
// graphs: the server and the client would then work with different numbers.
// The table the build ships holds for the shipped graphs: no entry is broken.
func TestTheShippedTableHoldsForTheGraphs(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	in := ids.Collect(func(visit func(ids.Node)) {
		for _, index := range store.Indexes() {
			g := store.Graph(index)
			var vars []int
			for _, sv := range g.SyncVars {
				if sv.Var != graph.NoVar {
					vars = append(vars, sv.Var)
				}
			}
			visit(ids.Node{Graph: index, Pos: -1, Fields: g.Fields, Vars: vars})
			for _, n := range g.Nodes {
				visit(ids.Node{Graph: index, Pos: n.Pos, Class: n.Class, State: n.State, Fields: n.Fields})
			}
		}
	})
	for _, f := range ids.Default().Verify(in) {
		if f.Level == ids.Broken {
			t.Errorf("%s (%s %s): %s", f.Name, f.Kind, f.Value, f.Message)
		}
	}
}
