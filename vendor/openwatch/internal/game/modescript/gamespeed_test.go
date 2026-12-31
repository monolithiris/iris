// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// A game speed on the mode entity leaves the mode graph's waits at their own length: the client's waits run on the statescript
// clock, which the speed list (reducer, read,
// only) never scales. Under the tutorial outro's 0.375 (0xB59 pos 239) a 2.1 s wait (pos 197) still lasts 2.1 s.
func TestAGameSpeedLeavesTheModeGraphsWaitsAlone(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 1, "states": [0, 1, 2], "entries": [], "nodes": [
		{"pos": 0, "class": "STUStatescriptStateScaleTime", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0, "server_only": 0,
		 "fields": {"m_isState": 1, "m_syncFrameCount": {"$": "STUConfigVarInt", "m_value": 0},
		 "m_fadeInFrameCount": {"$": "STUConfigVarInt", "m_value": 0}, "m_timeScalar": {"$": "STUConfigVarFloat", "m_value": 0.375}}},
		{"pos": 1, "class": "STUStatescriptStateWait", "uid": 1, "rid": 1, "remote": -1, "state": 1, "client_only": 0, "server_only": 0,
		 "fields": {"m_isState": 1, "m_timeout": {"$": "STUConfigVarFloat", "m_value": 2.1}}},
		{"pos": 2, "class": "STUStatescriptStateWait", "uid": 2, "rid": 2, "remote": -1, "state": 2, "client_only": 0, "server_only": 0,
		 "fields": {"m_isState": 1, "m_timeout": {"$": "STUConfigVarFloat", "m_value": 2.1}}}
		]}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	r := &Runner{Comp: runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{},
		Registry: nodes.New(), Graphs: store})}
	inst, err := r.Comp.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	r.Step(0)
	speed, wait, later := inst.State(0), inst.State(1), inst.State(2)
	speed.Begin(0)
	wait.Begin(0)
	frame := 1
	for ; wait.Active && frame < 1000; frame++ {
		r.Step(frame)
	}
	if seconds := float64(frame) * 0.016; seconds < 2.05 || seconds > 2.15 {
		t.Errorf("the 2.1 s wait under the speed lasted %.2f s, want 2.1", seconds)
	}
	speed.End(true)
	later.Begin(0)
	start := frame
	for ; later.Active && frame < 2000; frame++ {
		r.Step(frame)
	}
	if seconds := float64(frame-start) * 0.016; seconds < 2.05 || seconds > 2.15 {
		t.Errorf("the 2.1 s wait after the speed lasted %.2f s, want 2.1", seconds)
	}
}
