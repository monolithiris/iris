// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// The mission's graph gates the voice replacement on its story rules and body
// tags. Reading a static mission/hero table bypasses that original condition.
func TestAStoryVoiceOverrideFollowsItsAuthoredState(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[{"index":10,"states":[0],"nodes":[
		{"pos":0,"class":"STUStatescriptStateOverrideVoiceDef","state":0,"fields":{
		"m_target":{"$":"STUConfigVarGetOwner"},
		"m_override":{"$":"STUConfigVoiceDefinition","m_resourceKey":null,"m_voiceDef":"0x07A000000000019F"}}}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Entity: 7, Graphs: store, Names: scripttest.Names(),
		Registry: nodes.New(), World: &runtime.BaseWorld{}})
	inst, err := c.Create(store.Graph(10), runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	p := &Player{body: 7, hasBody: true, bodyScript: &driver.BodyScript{Comp: c}}
	m := &Match{}
	if got := m.graphVoice(p); got != 0 {
		t.Fatalf("inactive graph voice = %X, want none", got)
	}
	inst.State(0).Begin(0)
	if got := m.graphVoice(p); got != 0x07A000000000019F {
		t.Fatalf("active graph voice = %X, want the authored voice set (active %v, target %v, voice %v)", got, inst.State(0).Active,
			inst.Evaluate(inst.State(0).Node.Field("m_target"), nil), inst.Evaluate(inst.State(0).Node.Field("m_override"), nil))
	}
	inst.State(0).End(false)
	if got := m.graphVoice(p); got != 0 {
		t.Fatalf("voice after its state ended = %X, want none", got)
	}
}
