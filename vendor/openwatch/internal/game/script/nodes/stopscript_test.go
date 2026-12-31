// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// Catches: StopScript (STUStatescriptActionStopScript) leaving a root instance running because it was not made by a launch or an aura. Stock
// posts the stop event of the own instance (no m_instanceID) with no test of the instance's kind. Runs
// every real StopScript node without m_instanceID on a root instance of its graph made by Create (not launched); each must be
// gone from the component.
func TestStopScriptStopsRootInstanceOnEveryGraph(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	graphs := 0
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil || n.Class != stuname.STUStatescriptActionStopScript || n.ClientOnly || n.Fields[stuname.M_instanceID] != nil {
				continue
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				t.Fatalf("graph %#x: %v", index, err)
			}
			inst.RunNode(n, nil)
			if c.Instance(inst.ID) != nil {
				t.Fatalf("graph %#x n%d: root instance still on the component after StopScript", index, n.Pos)
			}
			graphs++
			break
		}
	}
	if graphs < 3 {
		t.Fatalf("ran on %d graphs, want >= 3", graphs)
	}
	t.Logf("ran on %d graphs", graphs)
}

// Catches: the hero root "logic" graph 0x8B6 (bot controller, launched by 0x10CF n42) running on for a body whose controller
// is not a bot. Its entry n0 goes to If n10 ("controller of self carries the bot component"), false -> StopScript n11 with no
// m_instanceID, which stops the instance; the client already ends it, the server kept its states
// (90C3BCEA, BooleanSwitch, CD46AF93 ...) running.
func TestBotControllerGraphStopsForHumanController(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	g := store.Graph(0x8B6)
	if g == nil {
		t.Skip("graph 0x8B6 not in the store")
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	c.RunFrame(1, nil)
	if c.Instance(inst.ID) != nil {
		var active []int
		for _, s := range inst.States() {
			if s.Active {
				active = append(active, s.Node.Pos)
			}
		}
		t.Fatalf("0x8B6 still runs for a human controller, active states at %v", active)
	}
}
