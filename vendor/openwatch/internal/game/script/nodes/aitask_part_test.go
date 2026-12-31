// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: an AITask (STUStatescriptStateAITask) wrote its part's graph into #13939e on every begin and never cleared it. The
// client's begin writes it only while the variable is unset or holds id 0, and its end (after the
// SubScript's own end) sets it back to 0 only while it still holds that part's graph.
func TestAnAITaskKeepsTheRunningPartAsTheClientDoes(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs":[
	{"index":1,"states":[0,1],"entries":[],"nodes":[
	{"pos":0,"rid":0,"state":0,"remote":-1,"class":"STUStatescriptStateAITask","fields":{"m_subscriptConfiguration":{
	 "$":"STUConfigVarGraphWithOverrides","m_graphWithOverrides":{"m_graph":"0x0580000000000002","m_overrides":[]}}}},
	{"pos":1,"rid":1,"state":1,"remote":-1,"class":"STUStatescriptStateAITask","fields":{"m_subscriptConfiguration":{
	 "$":"STUConfigVarGraphWithOverrides","m_graphWithOverrides":{"m_graph":"0x0580000000000003","m_overrides":[]}}}}]},
	{"index":2,"states":[],"entries":[],"nodes":[]},
	{"index":3,"states":[],"entries":[],"nodes":[]}],"bodies":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Names: scripttest.Names(), Registry: New(), Graphs: store,
		World: &tagWorld{tags: map[uint32]map[uint64]bool{}}})
	parent, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	part := func() uint64 {
		if v := c.EntityVar(runningPartVar, false); v != nil {
			if a, ok := v.Value().(expr.Asset); ok {
				return a.GUID & 0xFFFF
			}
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
