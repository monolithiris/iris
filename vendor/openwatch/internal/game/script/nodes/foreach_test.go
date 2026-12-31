// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"sort"
	"strings"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// graphRefs are the graphs a value names (m_graph anywhere under it).
func graphRefs(v any, out map[int]bool) {
	switch x := v.(type) {
	case data.Object:
		for k, e := range x {
			if k == "m_graph" {
				if guid := data.GUID(e); guid != 0 {
					out[int(guid&0xFFFFFFFF)] = true
				}
				continue
			}
			graphRefs(e, out)
		}
	case []any:
		for _, e := range x {
			graphRefs(e, out)
		}
	}
}

// scopesOf are the for-each scopes below an instance, in id order.
func scopesOf(c *runtime.Component, parent *runtime.Instance) []*runtime.Instance {
	var found []*runtime.Instance
	for _, inst := range c.Instances() {
		if inst.Scope && inst.Parent == parent {
			found = append(found, inst)
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].ID < found[b].ID })
	return found
}

// Catches: a for-each (STUStatescriptStateForEachValue) the server runs that begins nothing (the server once played only a plug that began a play
// state), an element without a scope of its own (its variable shared by every element), a kept element whose scope is made
// again when the list changes, or a scope that outlives its element or the state. Every server-run for-each whose list is a
// variable, in the graphs the heroes' bodies run or launch (>= 3 heroes), as the client's foreach.rs does it.
func TestForEachBeginsAScopePerElementOnRealHeroGraphs(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	heroes := map[int]map[string]bool{} // for-each graph -> the bodies that reach it
	for _, guid := range store.BodyGUIDs() {
		body := store.Bodies()[guid]
		seen := map[int]bool{}
		queue := append([]int(nil), body.Weapons...)
		for _, bg := range body.Graphs {
			queue = append(queue, bg.Graph)
		}
		for len(queue) > 0 {
			index := queue[0]
			queue = queue[1:]
			if seen[index] {
				continue
			}
			seen[index] = true
			g := store.Graph(index)
			if g == nil {
				continue
			}
			refs := map[int]bool{}
			for _, n := range g.Nodes {
				graphRefs(n.Fields, refs)
				if n.Class == stuname.STUStatescriptStateForEachValue && !n.ClientOnly {
					if heroes[index] == nil {
						heroes[index] = map[string]bool{}
					}
					heroes[index][strings.ToLower(body.Name)] = true
				}
			}
			for r := range refs {
				queue = append(queue, r)
			}
		}
	}
	reached, tested := map[string]bool{}, 0
	for index, bodies := range heroes {
		g := store.Graph(index)
		for _, n := range g.Nodes {
			if n.Class != stuname.STUStatescriptStateForEachValue || n.ClientOnly || n.State < 0 {
				continue
			}
			list, ok := expr.Lvalue(n.Fields[stuname.M_array])
			if !ok {
				continue // a list made by an expression (0CA2): its elements need a world
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
			if err != nil {
				t.Fatalf("graph %04X: %v", index, err)
			}
			inst.Initialized = true // its updates run (its entries do not: nothing else of the graph is on)
			inst.Write(list, true, expr.Array{7, 8, 9})
			state := inst.State(n.State)
			state.Begin(0)
			c.RunFrame(0, nil) // the plug's begins run in the instance's update
			scopes := scopesOf(c, inst)
			if len(scopes) != 3 {
				t.Errorf("graph %04X node %d: %d scopes for 3 elements", index, n.Pos, len(scopes))
				continue
			}
			element, hasVar := expr.Lvalue(n.Fields[stuname.M_out_Value])
			for i, s := range scopes {
				if s.ParentState != n.State || s.Graph != g {
					t.Errorf("graph %04X node %d: scope %d parent state %d graph %v", index, n.Pos, i, s.ParentState, s.Graph.Index)
				}
				if v := s.FindVar(element.Scope, element.ID, false); hasVar && (v == nil || !expr.Equal(v.Value(), []int{7, 8, 9}[i])) {
					t.Errorf("graph %04X node %d: scope %d holds %v, want element %d", index, n.Pos, i, v, []int{7, 8, 9}[i])
				}
			}
			for _, l := range graph.LinksOf(data.Obj(n.Fields[stuname.M_doByProxyPlug])) { // a state the plug begins is on in every scope
				if t2 := g.Node(l.Pos); t2 != nil && t2.State >= 0 && t2.Class == "STUStatescriptStateWait" {
					for i, s := range scopes {
						if st := s.State(t2.State); st == nil || !st.Active {
							t.Errorf("graph %04X node %d: plug state %d not on in scope %d", index, n.Pos, t2.Pos, i)
						}
					}
				}
			}
			inst.Write(list, true, expr.Array{9, 7}) // 8 leaves; 7 and 9 keep their scopes
			c.RunFrame(1, nil)
			after := scopesOf(c, inst)
			if len(after) != 2 || after[0] != scopes[0] || after[1] != scopes[2] || scopes[1].Held() {
				t.Errorf("graph %04X node %d: after the list changed scopes %v (before %v)", index, n.Pos, after, scopes)
			}
			state.End(false)
			if left := scopesOf(c, inst); len(left) != 0 {
				t.Errorf("graph %04X node %d: %d scopes after the state's end", index, n.Pos, len(left))
			}
			tested++
			for b := range bodies {
				reached[b] = true
			}
		}
	}
	names := make([]string, 0, len(reached))
	for b := range reached {
		names = append(names, b)
	}
	sort.Strings(names)
	t.Logf("for-each nodes tested %d, heroes whose graphs reach them: %v", tested, names)
	if tested < 2 || len(reached) < 3 {
		t.Errorf("tested %d for-each nodes reached by %d heroes (want >= 2 nodes, >= 3 heroes)", tested, len(reached))
	}
}
