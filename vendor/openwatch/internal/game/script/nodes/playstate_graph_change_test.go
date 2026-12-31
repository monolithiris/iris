// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"openwatch/internal/game/guidname"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Native D4C080 compares the resolved graph GUID, releases prior plays on a
// graph change, and launches the selected graph on its current targets. A schema
// value change alone does not replace an already running play of the same graph.
func TestPlayStateReplacesChildrenWhenItsSelectedGraphChanges(t *testing.T) {
	store, err := graph.Parse([]byte(`{"bodies":{},"graphs":[
	{"index":1,"states":[0],"entries":[],"nodes":[
	{"pos":0,"rid":0,"state":0,"remote":-1,"class":"STUStatescriptStatePlayScript","fields":{
	"m_isState":1,"m_graphWithOverridesHandle":{"$":"STUConfigVarDynamic","m_identifier":42,"m_global":0},
	"m_targets":{"$":"STUConfigVarGetOwner"}}}]},
	{"index":2,"states":[],"entries":[],"nodes":[]},
	{"index":3,"states":[],"entries":[],"nodes":[]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	world := &completionPlayWorld{}
	world.component = runtime.NewComponent(runtime.Config{Entity: 1, Names: scripttest.Names(), Graphs: store, Registry: nodes.New(), World: world})
	c := world.component
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	configure := func(index uint64, number int) {
		inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 42}, true, expr.Map{Items: []expr.MapItem{
			{Key: expr.Asset{GUID: guidname.IdentifierGraphOverridesKey}, Value: expr.Asset{GUID: 0x0580000000000000 | index}},
			{Key: expr.Asset{GUID: 0x0D80000000000021}, Value: number},
		}})
	}
	configure(2, 23)
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	if c.Running(2) == nil {
		t.Fatal("initial configured graph did not start")
	}
	configure(3, 77)
	c.RunFrame(1, nil)
	child := c.Running(3)
	if c.Running(2) != nil || child == nil {
		t.Fatal("selected graph change did not replace the old play")
	}
	if value := child.FindVar(expr.InstanceScope, 0x21, false); value == nil || value.Value() != 77 {
		t.Fatalf("replacement graph lost its current schema: %v", value)
	}
	configure(3, 88)
	c.RunFrame(2, nil)
	if c.Running(3) != child || child.FindVar(expr.InstanceScope, 0x21, false).Value() != 77 {
		t.Fatal("schema-only change replaced or rewrote an existing play")
	}
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 42}, true, nil)
	c.RunFrame(3, nil)
	if c.Running(3) != nil {
		t.Fatal("clearing the selected graph left its old play running")
	}
	configure(2, 99)
	c.RunFrame(4, nil)
	if child := c.Running(2); child == nil || child.FindVar(expr.InstanceScope, 0x21, false).Value() != 99 {
		t.Fatal("selecting another graph after clearing did not start a fresh play")
	}
	inst.State(0).End(false)
	if c.Running(2) != nil {
		t.Fatal("the replacement child outlived its owning play state")
	}
}
