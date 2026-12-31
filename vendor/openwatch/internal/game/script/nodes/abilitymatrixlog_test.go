// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: the matrix lines of an ability started by its hold button alone naming button 0 (sweep 2026-11-14: Sombra's
// Hack 0xB1B n99, Brigitte's Barrier Shield 0xEE3 n45 and Doomfist's Seismic Slam 0xB27 n0 logged "ability begin button=0"),
// so tools/matrix.py judged each row "ability on button N never began" though the run began, ended and cooled.
func TestAHoldStartedAbilityLogsItsHoldButton(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 1, "states": [0], "entries": [], "nodes": [
		{"pos": 0, "class": "STUStatescriptStateAbility", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0,
		 "server_only": 0, "fields": {"m_holdButton": {"$": "STUConfigVarInt", "m_value": 29}}}
		]}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	a, ok := inst.State(0).H.(*nodes.Ability)
	if !ok {
		t.Fatalf("hooks %T, want *nodes.Ability", inst.State(0).H)
	}
	var got []string
	eventlog.SetSink(func(l string) { got = append(got, l) })
	defer eventlog.SetSink(nil)
	was := eventlog.On
	defer func() { eventlog.On = was }()
	eventlog.On = true
	a.Flags |= nodes.AbilityRunning
	a.Stop()
	if len(got) == 0 || got[len(got)-1] != "matrix: ability end button=29" {
		t.Fatalf("lines %q, want the last to be the end on hold button 29", got)
	}
}
