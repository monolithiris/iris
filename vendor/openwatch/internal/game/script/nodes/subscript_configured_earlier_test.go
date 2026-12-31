// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"fmt"
	"openwatch/internal/game/guidname"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

func TestConfiguredSubScriptRunsItsEvaluatedGraph(t *testing.T) {
	for _, class := range []string{"STUStatescriptStateAITask", "STUStatescriptStateAIMissionFlowObjective", "STUStatescriptStateAIObjectiveWrapper"} {
		t.Run(class, func(t *testing.T) {
			store, err := graph.Parse([]byte(fmt.Sprintf(`{"graphs":[
			{"index":1,"states":[0],"entries":[],"nodes":[
			{"pos":0,"rid":0,"state":0,"remote":-1,"class":%q,"fields":{
			"m_isState":1,"m_subscriptConfiguration":{"$":"STUConfigVarDynamic","m_identifier":17,"m_global":0}}}]},
			{"index":2,"states":[],"entries":[],"nodes":[]}],"bodies":{}}`, class)))
			if err != nil {
				t.Fatal(err)
			}
			c := runtime.NewComponent(runtime.Config{Entity: 1, Names: scripttest.Names(), Registry: New(), Graphs: store, World: &runtime.BaseWorld{}})
			parent, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
			if err != nil {
				t.Fatal(err)
			}
			configuration := func(number int32) expr.Map {
				return expr.Map{Items: []expr.MapItem{
					{Key: expr.Asset{GUID: guidname.IdentifierGraphOverridesKey}, Value: expr.Asset{GUID: 0x0580000000000002}},
					{Key: expr.Asset{GUID: 0x0D80000000000021}, Value: number},
				}}
			}
			parent.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 17}, true, configuration(23))
			c.RunFrame(0, nil)
			parent.State(0).Begin(0)
			child := c.Running(2)
			if child == nil || child.Parent != parent {
				t.Fatal("configured child graph did not start under its owning state")
			}
			if got := child.FindVar(expr.InstanceScope, 0x21, false); got == nil || got.Value() != int32(23) {
				t.Fatalf("configured child lost its override: %v", got)
			}
			parent.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 17}, true, configuration(42))
			c.RunFrame(1, nil)
			if got := child.FindVar(expr.InstanceScope, 0x21, false).Value(); got != int32(42) {
				t.Fatalf("configured child did not observe updated override: %v", got)
			}
			parent.State(0).End(false)
			if c.Running(2) != nil {
				t.Fatal("configured child outlived its owning state")
			}
		})
	}
}

// taggedWorld is a world that knows its entities (runtime.Directory): the mode's, where an AITask keeps its part in #13939e.
type taggedWorld struct{ runtime.BaseWorld }

func (taggedWorld) Tagged(uint64) []uint32                { return nil }
func (taggedWorld) TagsOf(uint32) (map[uint64]bool, bool) { return nil, false }

// Catches: every AITask's begin overwrote #13939e and no end cleared it. The client's begin writes the part's graph
// only while the variable is unset or 0, and its end sets it back to 0 only when it still holds that part's graph.
func TestAnAITaskKeepsTheRunningPartAsTheClientDoesEarlier(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[
	{"index":1,"states":[0,1],"entries":[],"nodes":[
	{"pos":0,"rid":0,"state":0,"remote":-1,"class":"STUStatescriptStateAITask","fields":{
	"m_isState":1,"m_subscriptConfiguration":{"$":"STUConfigVarDynamic","m_identifier":17,"m_global":0}}},
	{"pos":1,"rid":1,"state":1,"remote":-1,"class":"STUStatescriptStateAITask","fields":{
	"m_isState":1,"m_subscriptConfiguration":{"$":"STUConfigVarDynamic","m_identifier":18,"m_global":0}}}]},
	{"index":2,"states":[],"entries":[],"nodes":[]},
	{"index":3,"states":[],"entries":[],"nodes":[]}],"bodies":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Names: scripttest.Names(), Registry: New(), Graphs: store, World: &taggedWorld{}})
	parent, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for id, g := range map[int]uint64{17: 0x0580000000000002, 18: 0x0580000000000003} {
		parent.Write(expr.VarRef{Scope: expr.InstanceScope, ID: id}, true,
			expr.Map{Items: []expr.MapItem{{Key: expr.Asset{GUID: guidname.IdentifierGraphOverridesKey}, Value: expr.Asset{GUID: g}}}})
	}
	c.RunFrame(0, nil)
	part := func() uint64 {
		if v := c.EntityVar(runningPartVar, false); v != nil {
			return valueID(v.Value()) & 0xFFFF
		}
		return 0
	}
	parent.State(0).Begin(0)
	if got := part(); got != 2 {
		t.Fatalf("first part began: #13939e = %X, want 2", got)
	}
	parent.State(1).Begin(0)
	if got := part(); got != 2 {
		t.Fatalf("a second part overwrote the running one: #13939e = %X, want 2", got)
	}
	parent.State(1).End(false)
	if got := part(); got != 2 {
		t.Fatalf("the second part's end cleared the first's: #13939e = %X, want 2", got)
	}
	parent.State(0).End(false)
	if got := part(); got != 0 {
		t.Fatalf("the part's end left #13939e = %X, want 0", got)
	}
	parent.State(1).Begin(0)
	if got := part(); got != 3 {
		t.Fatalf("a part after the cleared one: #13939e = %X, want 3", got)
	}
}

// Catches: arming a step sequencer kept no graph in #13938e. The client's arming writes the sequencer instance's graph
// id there while it is unset or 0 and its disarming sets it back to 0 while it still holds that id.
func TestAStepSequencerKeepsItsGraphWhileArmed(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[
	{"index":7,"states":[0],"entries":[],"nodes":[
	{"pos":0,"rid":0,"state":0,"remote":-1,"class":"STUStatescriptStateAIObjective","fields":{}}]}],"bodies":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Names: scripttest.Names(), Registry: New(), Graphs: store, World: &taggedWorld{}})
	inst, err := c.Create(store.Graph(7), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	seq, ok := stateOf[*stepSequence](inst.State(0))
	if !ok {
		t.Fatal("STUStatescriptStateAIObjective is not a stepSequence")
	}
	armed := func() uint64 {
		if v := c.EntityVar(armedObjectiveVar, false); v != nil {
			return valueID(v.Value())
		}
		return 0
	}
	seq.arm()
	if got, want := armed(), uint64(7)|uint64(graph.GraphType)<<48; got != want {
		t.Fatalf("armed: #13938e = %X, want %X", got, want)
	}
	seq.disarm()
	if got := armed(); got != 0 {
		t.Fatalf("disarmed: #13938e = %X, want 0", got)
	}
}
