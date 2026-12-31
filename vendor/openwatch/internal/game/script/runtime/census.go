// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import "openwatch/internal/game/script/graph"

// CensusSink is told what the graphs ask of their worlds and what of them runs unmodelled, as it happens: the per-world
// census of a headless run (a test sets Census before any game runs and reads it after). Every graph of every world is read
// through here: the config vars its world is asked (InstanceContext.Native, and Fact for a class the world knows), and the
// nodes the runtime runs with no model of their class or as a registered stub (Instance.RunNode, State.Begin).
type CensusSink interface {
	// Asked is a config var class inst asked its world while at was the node last run or begun on its component (nil:
	// another instance's, or none); answered is false when the world had no answer for it: null, or the class's default.
	Asked(inst *Instance, at *graph.Node, class string, answered bool)
	// Ran is a node of inst that ran with no model of its class (stub false: an action or condition that only follows
	// m_outPlug, a state of the base behaviour) or as a class registered as a stub (Registry.MarkStub).
	Ran(inst *Instance, node *graph.Node, stub bool)
}

// Census, when set, is the process's census (CensusSink). Nil, as in a server: nothing is counted, and what each place
// costs is one test of it.
var Census CensusSink

// LackedGraphSink is a CensusSink that is also told of the graphs asked for by index that the graph data does not hold. Every
// place that starts a graph by index skips such a graph (a body's, a made entity's, a map object's, a mode object's or mode entity's,
// a SubScript's or PlayScript's, a spawn job's or door arrival's script; the mode's own graph alone fails loudly), so without this a
// graph missing from the data shows in no census and no test.
type LackedGraphSink interface {
	// LackedGraph is a graph index asker (a node's class, or the kind of world or path that starts the graph) asked the graph
	// data for that it does not hold.
	LackedGraph(asker string, graph int)
}

// CensusLackedGraph tells the process's census, when it counts them (LackedGraphSink), that asker asked for a graph the data lacks.
// Nothing happens without a census, as in a server.
func CensusLackedGraph(asker string, index int) {
	if sink, ok := Census.(LackedGraphSink); ok {
		sink.LackedGraph(asker, index)
	}
}

// censusAsked tells the census of a config var class the instance asked its world.
func (i *Instance) censusAsked(sink CensusSink, class string, answered bool) {
	var at *graph.Node
	if inst, node := i.Comp.LastNode(); inst == i {
		at = node
	}
	sink.Asked(i, at, class, answered)
}

// censusRan tells the census of a node that ran, when its class has no model in the registry or is a stub.
func (i *Instance) censusRan(sink CensusSink, node *graph.Node) {
	switch r := i.Comp.registry; {
	case !r.Models(node.Class):
		sink.Ran(i, node, false)
	case r.Stub(node.Class):
		sink.Ran(i, node, true)
	}
}
