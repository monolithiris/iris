// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"fmt"
	"slices"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
)

// censusWorld answers one config var class and none other.
type censusWorld struct{ BaseWorld }

func (w *censusWorld) Native(cfg expr.Config, inst *Instance) expr.Value {
	if cfg["$"] == "STUConfigVarCensusAnswered" {
		return true
	}
	return w.BaseWorld.Native(cfg, inst)
}

// censusLines is a CensusSink that keeps what it is told.
type censusLines []string

func (c *censusLines) Asked(inst *Instance, at *graph.Node, class string, answered bool) {
	pos := -1
	if at != nil {
		pos = at.Pos
	}
	*c = append(*c, fmt.Sprintf("asked %X n%d %s %t", inst.Graph.Index, pos, class, answered))
}

func (c *censusLines) Ran(inst *Instance, node *graph.Node, stub bool) {
	*c = append(*c, fmt.Sprintf("ran %X n%d %s %t", inst.Graph.Index, node.Pos, node.Class, stub))
}

// TestTheCensusHearsWhatAWorldLeavesUnansweredAndWhatRunsUnmodelled: with Census set, every config var a graph's instance asks
// its world is told with whether the world answered (a class it has no answer for is null), and every node that runs with
// no model of its class, or as a stub, is told with the node; a modelled node and an entry are not. With Census nil nothing
// is told.
func TestTheCensusHearsWhatAWorldLeavesUnansweredAndWhatRunsUnmodelled(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[{"index":7,"states":[0],"entries":[],"nodes":[
	{"pos":0,"rid":0,"state":0,"remote":-1,"class":"STUStatescriptStateCensusUnmodelled","fields":{}},
	{"pos":1,"rid":1,"state":-1,"remote":-1,"class":"STUStatescriptActionCensusUnmodelled","fields":{}},
	{"pos":2,"rid":2,"state":-1,"remote":-1,"class":"STUStatescriptActionCensusStub","fields":{}},
	{"pos":3,"rid":3,"state":-1,"remote":-1,"class":"STUStatescriptActionCensusModelled","fields":{}}]}],"bodies":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	registry := NewRegistry()
	follow := func(inst *Instance, node *graph.Node, _ *State) bool { return inst.Follow(node, "m_outPlug", nil) }
	registry.Handler(follow, "STUStatescriptActionCensusStub", "STUStatescriptActionCensusModelled")
	registry.MarkStub("STUStatescriptActionCensusStub")
	c := NewComponent(Config{Entity: 1, Names: scripttest.Names(), Registry: registry, Graphs: store, World: &censusWorld{}})
	inst, err := c.Create(store.Graph(7), NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	run := func() {
		ctx := inst.Context(nil)
		ctx.Native(expr.Config{"$": "STUConfigVarCensusAnswered"})
		ctx.Native(expr.Config{"$": "STUConfigVarCensusUnanswered"})
		for pos := 1; pos <= 3; pos++ {
			inst.RunNode(inst.Graph.Nodes[pos], nil)
		}
		inst.State(0).Begin(0)
		inst.State(0).End(false)
	}
	var heard censusLines
	Census = &heard
	run()
	Census = nil
	want := []string{
		"asked 7 n-1 STUConfigVarCensusAnswered true",
		"asked 7 n-1 STUConfigVarCensusUnanswered false",
		"ran 7 n1 STUStatescriptActionCensusUnmodelled false",
		"ran 7 n2 STUStatescriptActionCensusStub true",
		"ran 7 n0 STUStatescriptStateCensusUnmodelled false",
	}
	if !slices.Equal(heard, want) {
		t.Fatalf("the census heard\n%q\nwant\n%q", heard, want)
	}
	run()
	if len(heard) != len(want) {
		t.Fatalf("with Census nil the census still heard %q", heard[len(want):])
	}
}

// Catches: a read of a class the world has no answer for that builds its warnings again (a Warner, a key, the line's
// arguments) once they were given: a polled state reads it at every update. Each line is written once, and a later read
// allocates nothing.
func TestAnUnansweredNativeWarnsOnceAndThenAllocatesNothing(t *testing.T) {
	lines := 0
	warn := &expr.Warner{Log: func(string, ...any) { lines++ }}
	c := NewComponent(Config{Names: &expr.Names{}, Warn: warn})
	inst := &Instance{Comp: c, ID: 1, Initialized: true, Graph: &graph.Graph{Index: 0x12}}
	c.instances.set(1, inst)
	ctx, cfg := inst.Context(nil), expr.Config{"$": "STUConfigVarNoAnswer"}
	for range 3 {
		if v := ctx.Native(cfg); v != nil {
			t.Fatalf("an unanswered class reads %v, want null", v)
		}
	}
	if lines != 2 { // the world's "not computed" and the graph's "has no answer"
		t.Errorf("%d lines after three reads, want 2", lines)
	}
	if n := testing.AllocsPerRun(100, func() { ctx.Native(cfg) }); n != 0 {
		t.Errorf("a read after the warnings allocates %.0f times, want 0", n)
	}
}
