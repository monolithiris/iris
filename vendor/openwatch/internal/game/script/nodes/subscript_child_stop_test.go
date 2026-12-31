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

// subScriptRig is a component whose graph 1 has a SubScript (state 0) of graph 2 with the given extra fields; nothing run.
func subScriptRig(t *testing.T, fields string) (*runtime.Component, *runtime.Instance) {
	t.Helper()
	return subScriptRigWithGraph(t, fields, `"0x0580000000000002"`)
}

func subScriptRigWithGraph(t *testing.T, fields, reference string) (*runtime.Component, *runtime.Instance) {
	t.Helper()
	store, err := graph.Parse([]byte(`{"graphs":[
	{"index":1,"states":[0],"entries":[],"nodes":[
	{"pos":0,"rid":0,"uid":0,"state":0,"remote":-1,"class":"STUStatescriptStateSubScript","fields":{"m_isState":1,
	"m_subscriptConfiguration":{"$":"STUStatescriptSubScriptConfiguration","m_subscriptConfiguration":{
	"$":"STUStatescriptSubScriptConfigurationData","m_graphVar":{"$":"STUConfigVarStatescriptGraph","m_graph":` + reference + `}}}` +
		fields + `}}]},
	{"index":2,"states":[],"entries":[],"nodes":[]}],"bodies":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Names: scripttest.Names(), Registry: nodes.New(), Graphs: store, World: &runtime.BaseWorld{}})
	parent, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	return c, parent
}

// A child's stop finishes its SubScript only while the SubScript is in the begin the child was made in and still holds it:
// the stop compares the SubScript's begin counter (+0x44) with the one the child recorded (+0x30), and
// compares the SubScript's child id (+0x1C8) with the child's. Here a SubScript that keeps its child past its end
// (m_continueSubScriptAfterStateEnds) begins again with a new child, and the old child's stop leaves it on.
func TestAnOldChildsStopLeavesItsSubScriptOn(t *testing.T) {
	t.Parallel()
	c, parent := subScriptRig(t, `, "m_continueSubScriptAfterStateEnds": 1`)
	sub := parent.State(0)
	sub.Begin(0)
	old := c.Running(2)
	sub.End(false)
	sub.Begin(0)
	if old == nil || len(c.Instances()) != 3 {
		t.Fatalf("rig: the SubScript's second begin made no new child")
	}
	c.Stop(old)
	c.RunFrame(1, nil)
	if !sub.Active {
		t.Errorf("the old child's stop finished the SubScript begun again")
	}
}

// A child's stop leaves its SubScript on when the node's m_continueStateAfterSubScriptEnds (+0x109) is set: clears
// the child id and requests the finish only when the byte is 0.
func TestAChildsStopLeavesItsSubScriptOnWhenTheNodeSaysSo(t *testing.T) {
	t.Parallel()
	c, parent := subScriptRig(t, `, "m_continueStateAfterSubScriptEnds": 1`)
	sub := parent.State(0)
	sub.Begin(0)
	c.Stop(c.Running(2))
	c.RunFrame(1, nil)
	if !sub.Active {
		t.Errorf("the child's stop finished a SubScript whose node continues after its child ends")
	}
}

// Without either, a child's stop finishes its SubScript.
func TestAChildsStopFinishesItsSubScript(t *testing.T) {
	t.Parallel()
	c, parent := subScriptRig(t, ``)
	sub := parent.State(0)
	sub.Begin(0)
	c.Stop(c.Running(2))
	c.RunFrame(1, nil)
	if sub.Active {
		t.Errorf("the child's stop left its SubScript on")
	}
}

// requests a finish when no child was made and the continue-state flag is clear.
func TestAnEmptySubScriptFollowsTheContinueStateFlag(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, reference, fields string
		active                  bool
	}{
		{name: "null", reference: `null`},
		{name: "zero GUID", reference: `"0x0000000000000000"`},
		{name: "continue", reference: `null`, fields: `, "m_continueStateAfterSubScriptEnds": 1`, active: true},
		{name: "missing nonzero asset", reference: `"0x0580000000000003"`, active: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, parent := subScriptRigWithGraph(t, tc.fields, tc.reference)
			sub := parent.State(0)
			sub.Begin(0)
			c.RunFrame(1, nil)
			if sub.Active != tc.active {
				t.Fatalf("SubScript active %t, want %t", sub.Active, tc.active)
			}
			if len(c.Instances()) != 1 {
				t.Fatal("an unresolved reference made a child")
			}
		})
	}
}
