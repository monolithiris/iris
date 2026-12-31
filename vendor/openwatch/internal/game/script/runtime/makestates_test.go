// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"testing"

	"openwatch/internal/game/script/graph"
)

// MakeStates makes what State makes one by one in index order: the ones made before stay, first, and a graph entry without a node has none.
func TestMakeStatesMakesTheStatesInIndexOrder(t *testing.T) {
	g := &graph.Graph{}
	for i := range 6 {
		g.States = append(g.States, &graph.Node{Pos: 10 + i, State: i})
	}
	g.States[2] = nil
	made := func(all bool) *Instance {
		inst := &Instance{Graph: g, Comp: &Component{registry: NewRegistry()}}
		inst.State(3)
		if all {
			inst.MakeStates()
			inst.MakeStates()
		}
		for i := range g.States {
			inst.State(i)
		}
		return inst
	}
	want, got := made(false), made(true)
	if len(got.states) != 5 || got.StateChanges != want.StateChanges || got.Comp.Structure != want.Comp.Structure {
		t.Fatalf("%d states, %d changes, want %d, %d", len(got.states), got.StateChanges, len(want.states), want.StateChanges)
	}
	for i, s := range got.states {
		if w := want.states[i]; s.Index != w.Index || s.Node != w.Node || s.Inst != got || s.H == nil || got.State(s.Index) != s {
			t.Fatalf("state %d is %+v, want index %d", i, s, w.Index)
		}
	}
}
