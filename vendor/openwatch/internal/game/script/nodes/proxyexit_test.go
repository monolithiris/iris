// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// heardBroadcasts records the messages a graph broadcasts to the world.
type heardBroadcasts struct {
	runtime.BaseWorld
	messages []uint64
}

func (w *heardBroadcasts) Broadcast(message uint64, params *runtime.Params, sender uint32) {
	w.messages = append(w.messages, message)
}

// Catches: the proxy's exit (STUStatescriptStateProxyExit) running as a plain state, its m_exitSubgraphPlug never followed. The
// units' common graph 0x2535 holds the one in the data, n91 (proxy 107), inside the for-each n74's per-element plug (numbered
// 107): begun in that element's scope it begins its node in the instance that holds the element (: an event at
// its node for each holder), where it follows the exit, n90's broadcast of 0x114D; its end ends the holder's. Begun in the
// instance itself it follows the exit there.
func TestTheProxysExitRunsItsExitInTheInstanceThatHoldsTheElement(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	g := store.Graph(0x2535)
	if g == nil {
		t.Fatal("graph 2535 is not in the data")
	}
	var exit, each *graph.Node
	for _, n := range g.Nodes {
		switch {
		case n == nil:
		case n.Class == "STUStatescriptStateProxyExit":
			exit = n
		case n.Class == stuname.STUStatescriptStateForEachValue && runtime.SectionOfPlug(n.Field(stuname.M_doByProxyPlug)) == 107:
			each = n
		}
	}
	if exit == nil || each == nil {
		t.Fatalf("graph 2535: proxy exit %v, for-each of proxy 107 %v", exit, each)
	}
	const broadcast = 0x024000000000114D
	newRig := func() (*heardBroadcasts, *runtime.Component, *runtime.Instance) {
		w := &heardBroadcasts{}
		c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: w, Registry: nodes.New(), Graphs: store})
		inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
		if err != nil {
			t.Fatal(err)
		}
		return w, c, inst
	}

	w, c, inst := newRig()
	scope, err := c.CreateScope(inst, each.State)
	if err != nil {
		t.Fatal(err)
	}
	inner, outer := scope.NodeState(exit), inst.NodeState(exit)
	inner.Begin(0)
	c.RunFrame(1, nil)
	if !outer.Active || len(w.messages) != 1 || w.messages[0] != broadcast {
		t.Fatalf("begun in the element's scope: the holder's n%d on %v, broadcasts %X; want on and one 0x114D", exit.Pos, outer.Active, w.messages)
	}
	inner.End(false)
	if outer.Active {
		t.Errorf("the element's n%d ended: the holder's is still on", exit.Pos)
	}

	w, c, inst = newRig()
	inst.NodeState(exit).Begin(0)
	c.RunFrame(1, nil)
	if len(w.messages) != 1 || w.messages[0] != broadcast {
		t.Errorf("begun in the instance: broadcasts %X, want one 0x114D", w.messages)
	}
}
