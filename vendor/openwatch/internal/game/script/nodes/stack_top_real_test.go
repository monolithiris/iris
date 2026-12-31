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

// Catches: a stack-top switch (a BooleanSwitch whose condition is STUConfigVarWouldVarStackToTop) of a real graph whose true subgraph stays on
// after a stack entry above its priority goes on its variable, when the entry leaves the value as it was (the switch's own
// graph holds a valueless Stack entry there: 0x95 s29, 0x139 s61, 0x776 s53, 0x168C s24, 0x187F s23). A stack entry going on
// or off tells the variable's watchers whatever its value. The
// server twin of the client's ow-script tests/stack_top_graphs.rs; graph 0x2C5 s22 (entity var 33) among the checked.
func TestAStackTopSwitchFollowsItsVariableOnRealGraphs(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	var checked []int
	var stayed []int
	for _, index := range store.Indexes() {
		g := store.Graph(index)
		if g == nil {
			continue
		}
		byPos := map[int]*graph.Node{}
		for _, n := range g.Nodes {
			byPos[n.Pos] = n
		}
		for _, n := range g.Nodes {
			if n.State < 0 || n.Class != "STUStatescriptStateBooleanSwitch" {
				continue
			}
			cond := data.Obj(n.Fields["m_condition"])
			if cond == nil || data.Str(cond["$"]) != stuname.STUConfigVarWouldVarStackToTop {
				continue
			}
			ref, ok := expr.Lvalue(cond[stuname.M_var])
			if !ok || ref.ID == 0 {
				continue
			}
			plug := data.Obj(n.Fields["m_trueSubgraphPlug"])
			var kids []int
			if plug != nil {
				for _, link := range graph.LinksOf(plug) {
					if kid := byPos[link.Pos]; kid != nil && kid.State >= 0 {
						kids = append(kids, kid.State)
					}
				}
			}
			if len(kids) == 0 {
				continue
			}
			c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: victim, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
			inst, err := c.Create(g, runtime.NoID, nil, -1, nil, true)
			if err != nil {
				continue
			}
			c.RunFrame(0, nil)
			sw := inst.State(n.State)
			if sw.Active {
				sw.End(false) // begun by the graph's entry before this test's world had the variable: begin it afresh
			}
			on := func() bool {
				for _, k := range kids {
					if s := inst.State(k); s != nil && s.Active {
						return true
					}
				}
				return false
			}
			sw.Begin(0)
			c.RunFrame(1, nil)
			if !sw.Active || !on() {
				continue // the check did not hold at once, or a kid ended by itself: nothing to watch
			}
			sw.Link(ref, 0, 1e6, true, true) // an entry above every level, held by the switch's own state as in the client test
			for frame := 2; frame < 6; frame++ {
				c.RunFrame(frame, nil)
			}
			var act []int
			for _, k := range kids {
				if s := inst.State(k); s != nil && s.Active {
					act = append(act, k)
				}
			}
			t.Logf("graph %#x s%d var %d/%d: covered -> true subgraph on=%v kids %v active %v cond %v links %d", g.Index, n.State, ref.Scope, ref.ID, on(), kids, act, sw.Evaluate(n.Fields["m_condition"], false), len(inst.FindVar(ref.Scope, ref.ID, false).Links))
			if on() {
				stayed = append(stayed, g.Index)
			}
			checked = append(checked, g.Index)
			break
		}
	}
	has2C5 := false
	for _, index := range checked {
		has2C5 = has2C5 || index == 0x2C5
	}
	if !has2C5 || len(checked) < 3 {
		t.Fatalf("checked %d graphs %#x (want >= 3 with 0x2C5)", len(checked), checked)
	}
	if len(stayed) != 0 {
		t.Errorf("covered but the true subgraph stayed on: %#x", stayed)
	}
}
