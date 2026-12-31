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

// fadeWorld knows its entities (runtime.Directory), as a match's mode world does; the fade runs in a world without them too.
type fadeWorld struct{ runtime.BaseWorld }

func (*fadeWorld) Tagged(uint64) []uint32                { return nil }
func (*fadeWorld) TagsOf(uint32) (map[uint64]bool, bool) { return nil, false }

// A fade with a hold (the tutorial's 0xB40 pos 564: 0.3 s in, 0.6 s black, 0.3 s out) is done when the hold is over, which its
// payload bit says, and ends itself when it has faded out, as the client's does; one with no hold stays on,
// black, until the server's bit (main's fade_test, after its fade.go).
func TestAFadeEndsItselfAfterItsLength(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 1, "states": [0, 1], "entries": [], "nodes": [
		{"pos": 0, "class": "STUStatescriptStateUXFadePresenter", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0, "server_only": 0,
		 "fields": {"m_isState": 1, "m_fadeInDuration": {"$": "STUConfigVarFloat", "m_value": 0.3},
		 "m_fadeLength": {"$": "STUConfigVarFloat", "m_value": 0.6}, "m_fadeOutDuration": {"$": "STUConfigVarFloat", "m_value": 0.3}}},
		{"pos": 1, "class": "STUStatescriptStateUXFadePresenter", "uid": 1, "rid": 1, "remote": -1, "state": 1, "client_only": 0, "server_only": 0,
		 "fields": {"m_isState": 1, "m_fadeInDuration": {"$": "STUConfigVarFloat", "m_value": 0.3},
		 "m_fadeOutDuration": {"$": "STUConfigVarFloat", "m_value": 0.3}}}
		]}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, world := range []runtime.World{&fadeWorld{}, &runtime.BaseWorld{}} {
		fadeRuns(t, store, world)
	}
}

// A fade times itself in a world that knows no entities too (a player's body: the Tutorial's 0xB40 n109); before, it stayed on there
// and the client, which ends its own, began it again every frame.
func fadeRuns(t *testing.T, store *graph.Store, world runtime.World) {
	t.Helper()
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: world, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	inst.State(1).Begin(0)
	for frame := 1; frame <= 100; frame++ {
		c.RunFrame(frame, nil)
		ms := frame * 16
		held, done := inst.State(0), inst.State(0).H.Payload()["value"] == true
		if want := ms < 1200; held.Active != want {
			t.Fatalf("at %d ms the fade with a hold is on: %v, want %v", ms, held.Active, want)
		}
		if want := ms >= 900 && ms < 1200; held.Active && done != want {
			t.Fatalf("at %d ms its done bit is %v, want %v", ms, done, want)
		}
		if !inst.State(1).Active {
			t.Fatalf("at %d ms the fade with no hold ended", ms)
		}
	}
}
