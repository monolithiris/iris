// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// subScriptsOf lists the SubScript (STUStatescriptStateSubScript) state nodes of a graph with the graph index each one starts.
func subScriptsOf(g *graph.Graph) map[*graph.Node]int {
	out := map[*graph.Node]int{}
	for _, n := range g.Nodes {
		if n.Class != stuname.STUStatescriptStateSubScript || n.State < 0 {
			continue
		}
		v := n.Field(stuname.M_subscriptConfiguration + "." + stuname.M_subscriptConfiguration + "." + stuname.M_graphVar + ".m_graph")
		if data.IsGUIDText(v) && data.GUID(v) != 0 {
			out[n] = int(data.GUID(v) & 0xFFFF)
		}
	}
	return out
}

// running counts the live instances of a graph on a component.
func running(c *runtime.Component, index int) []*runtime.Instance {
	var out []*runtime.Instance
	for _, inst := range c.Instances() {
		if inst.Graph != nil && inst.Graph.Index == index {
			out = append(out, inst)
		}
	}
	return out
}

// Catches: a SubScript that shares or replaces a child the same graph already runs on the entity. Stock starts one
// child per node: its only lookup takes a recycled instance of the graph off the parent's free list, never a running
// one. Real instances: the mode tree CBB (n78 11A6, n82 3F2) and the map definition's C36 (n49 11A6, n53 3F2) on one entity
// (gm2: the +0xF0 definition is the mode entity), and hero graphs that start the same graph from two places.
func TestEverySubScriptStartsItsOwnChildEvenWhenTheGraphRuns(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	tree, def := store.Graph(0xCBB), store.Graph(0xC36)
	if tree == nil || def == nil {
		t.Skip("mode graphs CBB/C36 are not in the data")
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{},
		Registry: nodes.New(), Graphs: store})
	var begun []*runtime.State
	for _, g := range []*graph.Graph{tree, def} {
		inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
		if err != nil {
			t.Fatalf("graph %X: %v", g.Index, err)
		}
		for n, child := range subScriptsOf(g) {
			if child == 0x11A6 || child == 0x3F2 {
				st := inst.State(n.State)
				if !st.Active {
					st.Begin(0)
				}
				begun = append(begun, st)
			}
		}
	}
	for _, index := range []int{0x11A6, 0x3F2} {
		if got := len(running(c, index)); got != 2 {
			t.Errorf("graph %X runs %d times, want 2 (one child per SubScript)", index, got)
		}
	}
	if len(begun) == 0 {
		t.Fatal("no SubScript of 11A6/3F2 found in CBB/C36")
	}
	begun[0].End(true) // one node's end takes only its own child
	if got := len(running(c, 0x11A6)) + len(running(c, 0x3F2)); got != 3 {
		t.Errorf("%d children left after one SubScript ended, want 3", got)
	}

	// Hero graphs: a graph whose SubScripts start one graph from two nodes gets two children.
	heroes := map[string]bool{}
	for _, guid := range store.BodyGUIDs() {
		body := store.Bodies()[guid]
		for _, bg := range body.Graphs {
			g := store.Graph(bg.Graph)
			if g == nil {
				continue
			}
			byChild := map[int][]*graph.Node{}
			for n, child := range subScriptsOf(g) {
				byChild[child] = append(byChild[child], n)
			}
			for child, list := range byChild {
				if len(list) < 2 || store.Graph(child) == nil || list[0].State == list[1].State {
					continue
				}
				hc := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{},
					Registry: nodes.New(), Graphs: store})
				inst, err := hc.Create(g, runtime.NoID, nil, -1, nil, true)
				if err != nil {
					continue
				}
				before := len(running(hc, child))
				for _, n := range list[:2] {
					if st := inst.State(n.State); !st.Active {
						st.Begin(0)
					}
				}
				if got := len(running(hc, child)) - before; got < 2 {
					t.Errorf("%s graph %X: two SubScripts of %X made %d children, want 2", body.Name, g.Index, child, got)
				}
				heroes[body.Name] = true
				break
			}
		}
	}
	t.Logf("heroes checked: %v", heroes)
	if len(heroes) < 2 {
		t.Errorf("found %d heroes with two SubScripts of one graph, want >= 2", len(heroes))
	}
}

// Catches: a SubScript whose m_continueSubScriptAfterStateEnds (STUStatescriptStateSubScriptBase +0x108 -> node +0x1ca) is set destroying its child at the end; stock's end
// only clears the child id then, and the child runs on.
func TestASubScriptThatKeepsItsChildLetsItRunOn(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	kept, plain, keepNodes := 0, 0, 0
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		for n, child := range subScriptsOf(g) {
			keep := data.Truthy(n.Field(stuname.M_continueSubScriptAfterStateEnds))
			if keep {
				keepNodes++
			}
			if store.Graph(child) == nil {
				continue
			}
			if (keep && kept >= 3) || (!keep && plain >= 3) {
				continue
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{},
				Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				continue
			}
			st := inst.State(n.State)
			if st.Active {
				continue
			}
			before := len(running(c, child))
			st.Begin(0)
			if len(running(c, child)) != before+1 {
				continue // the child ended itself at once
			}
			st.End(true)
			left := len(running(c, child)) - before
			if keep && left != 1 {
				t.Errorf("graph %X node %d keeps its child %X, but %d run after its end", index, n.Pos, child, left)
			}
			if !keep && left != 0 {
				t.Errorf("graph %X node %d: child %X still runs after the end", index, n.Pos, child)
			}
			if keep {
				kept++
			} else {
				plain++
			}
		}
	}
	t.Logf("SubScripts with "+stuname.M_continueSubScriptAfterStateEnds+" set: %d; checked: %d keep their child, %d do not", keepNodes, kept, plain)
	if plain == 0 {
		t.Error("no SubScript checked")
	}
}
