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
	"openwatch/internal/game/stu/stuname"
)

const chaseClass = "STUStatescriptStateChaseVar"

// chaseNodes calls fn for each ChaseVar state of the real hero graphs that keep says to keep (once per graph and node).
func chaseNodes(t *testing.T, keep func(n *graph.Node) bool, fn func(index int, g *graph.Graph, n *graph.Node)) {
	store := scripttest.Graphs(t)
	seen := map[[2]int]bool{}
	for _, guid := range store.BodyGUIDs() {
		for _, bg := range store.Bodies()[guid].Graphs {
			g := store.Graph(bg.Graph)
			if g == nil {
				continue
			}
			for _, n := range g.Nodes {
				if n == nil || n.Class != chaseClass || n.State < 0 || !keep(n) || seen[[2]int{bg.Graph, n.Pos}] {
					continue
				}
				seen[[2]int{bg.Graph, n.Pos}] = true
				fn(bg.Graph, g, n)
			}
		}
	}
}

func literalNumber(cfg any) bool {
	o, ok := cfg.(data.Object)
	if !ok {
		return cfg == nil
	}
	class := data.Str(o["$"])
	return class == "STUConfigVarFloat" || class == "STUConfigVarInt"
}

func arrivalTimers(inst *runtime.Instance, st *runtime.State) (n, at int) {
	inst.CancelWhere(func(e *runtime.Event) bool {
		if e.State == st && e.Kind == runtime.Timer && e.Param == 0 {
			n, at = n+1, e.Time
		}
		return false
	})
	return n, at
}

func begunChase(t *testing.T, index int, g *graph.Graph, n *graph.Node) (*runtime.Component, *runtime.Instance, *runtime.State) {
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, Registry: nodes.New(), Graphs: scripttest.Graphs(t)})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatalf("graph %d: %v", index, err)
	}
	c.RunFrame(0, nil)
	st := inst.State(n.State)
	if st.Active {
		return c, inst, nil // begun by the graph itself, at a time of its own
	}
	st.Begin(0)
	return c, inst, st
}

// Catches: a ChaseVar with a duration whose destination is not a literal number given the arrival timer at the duration.
// times a duration chase only when its rate and destination are absent or STUConfigVarFloat/Int (and it
// names no object or bone); any other is stepped by the tick (: the share step/remaining toward the
// destination as it is at each step) and arrives there, with no timer.
func TestADurationChaseTowardAComputedDestinationIsSteppedOnRealGraphs(t *testing.T) {
	t.Parallel()
	graphs := map[int]bool{}
	chaseNodes(t, func(n *graph.Node) bool {
		return data.Truthy(n.Fields[stuname.M_fixedDuration]) && !literalNumber(n.Fields["m_destination"]) &&
			n.Fields["m_destinationObject"] == nil && n.Fields["m_destinationBone"] == nil
	}, func(index int, g *graph.Graph, n *graph.Node) {
		_, inst, st := begunChase(t, index, g, n)
		if st == nil || !st.Active {
			return
		}
		graphs[index] = true
		if count, _ := arrivalTimers(inst, st); count != 0 {
			t.Errorf("graph %#x node %d: %d arrival timers, want none (stepped)", index, n.Pos, count)
		}
	})
	t.Logf("duration chases toward a computed destination on %d graphs: %v", len(graphs), graphs)
	if len(graphs) < 3 {
		t.Fatalf("%d graphs, want >= 3", len(graphs))
	}
}

// Catches: a write by others that a ChaseVar goes on from (m_onVarInterrupt = 1, or a server write) keeping the time left of its
// duration and its old arrival timer. Stock timer param 2 runs the whole setup again: the
// duration in full from now, and cancels the old arrival timer before it sets the new one.
func TestAWriteByOthersStartsADurationChaseAgainOnRealGraphs(t *testing.T) {
	t.Parallel()
	graphs := map[int]bool{}
	chaseNodes(t, func(n *graph.Node) bool {
		_, ok := expr.Lvalue(n.Fields["m_out_Var"])
		return ok && data.Truthy(n.Fields[stuname.M_fixedDuration]) && literalNumber(n.Fields[stuname.M_fixedDuration]) && literalNumber(n.Fields["m_destination"]) && literalNumber(n.Fields[stuname.M_rate]) &&
			n.Fields["m_destinationObject"] == nil && n.Fields["m_destinationBone"] == nil
	}, func(index int, g *graph.Graph, n *graph.Node) {
		c, inst, st := begunChase(t, index, g, n)
		if st == nil || !st.Active {
			return
		}
		count, at := arrivalTimers(inst, st)
		duration := at - c.Now
		if count != 1 || duration <= 3*c.FrameMS {
			return // too short to write into before it arrives
		}
		c.RunFrame(1, nil)
		c.RunFrame(2, nil)
		if !st.Active {
			return
		}
		target, _ := expr.Lvalue(n.Fields["m_out_Var"])
		inst.WriteRestarting(target, 0.5)
		graphs[index] = true
		count, at = arrivalTimers(inst, st)
		if count != 1 || at != c.Now+duration {
			t.Errorf("graph %#x node %d: %d arrival timers, at %d; want 1 at now %d + the full %d ms", index, n.Pos, count, at, c.Now, duration)
		}
	})
	t.Logf("duration chases written into on %d graphs: %v", len(graphs), graphs)
	if len(graphs) < 3 {
		t.Fatalf("%d graphs, want >= 3", len(graphs))
	}
}
