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

// The Assassin's graph 0x13C3 hacks 0.1 s into its Wait n158 (its begin plug runs STUStatescriptActionHack n160): the engine is told,
// with the entity whose graph ran it.
// Catches: the action run as the plain base state (no factory), so the engine never hears of the hack.
func TestTheAssassinsHackTellsTheEngine(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	g := store.Graph(0x13C3)
	if g == nil {
		t.Fatal("graph 0x13C3 not in the data")
	}
	w := &orderWorld{}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 9, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	var wait *graph.Node
	for _, n := range g.Nodes {
		if n != nil && n.Pos == 158 {
			wait = n
		}
	}
	if wait == nil || wait.State < 0 {
		t.Fatal("0x13C3 n158 is no state")
	}
	w.orders = nil
	inst.State(wait.State).Begin(0)
	for _, o := range w.orders {
		if o.Class == nodes.HackClass && o.Source == 9 {
			return
		}
	}
	t.Errorf("the engine was told %+v, want a hack from entity 9", w.orders)
}
