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

// The client's Ability button hook posts timer param 1 at now whether the state is
// active or not, unless one is already queued for the state. The
// old server rule posted none while inactive and one per press while active.
func TestAnAbilityPressPostsOneTimerActiveOrNot(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 1, "states": [0], "entries": [], "nodes": [
		{"pos": 0, "class": "STUStatescriptStateAbility", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0,
		 "server_only": 0, "fields": {"m_startButton": {"$": "STUConfigVarInt", "m_value": 35}}}
		]}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	s := inst.State(0)
	a, ok := s.H.(*nodes.Ability)
	if !ok {
		t.Fatalf("hooks %T, want *nodes.Ability", s.H)
	}
	timers := func() int {
		n := 0
		for _, e := range inst.Queue() {
			if e.Kind == runtime.Timer && e.State == s && e.Param == 1 {
				n++
			}
		}
		return n
	}
	if s.Active {
		t.Fatal("state active before its begin")
	}
	a.Button(35, true)
	a.Button(35, true)
	if got := timers(); got != 1 {
		t.Fatalf("inactive: %d timers param 1 after two presses, want 1", got)
	}
	inst.CancelWhere(func(e *runtime.Event) bool { return e.State == s })
	s.Begin(0)
	before := timers()
	a.Button(35, true)
	a.Button(35, true)
	if got := timers(); got != max(before, 1) {
		t.Fatalf("active: %d timers param 1 after two presses (%d before), want %d", got, before, max(before, 1))
	}
}

// posts timer param 1 on the release edge too (edge +0x34 clear: no press record, the timer still), active or not, unless
// one is queued, and posts nothing for a button that is not the ability's.
func TestAnAbilityReleasePostsTheTimerWithoutARecord(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 1, "states": [0], "entries": [], "nodes": [
		{"pos": 0, "class": "STUStatescriptStateAbility", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0,
		 "server_only": 0, "fields": {"m_startButton": {"$": "STUConfigVarInt", "m_value": 35}}}
		]}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	s := inst.State(0)
	a := s.H.(*nodes.Ability)
	timers := func() int {
		n := 0
		for _, e := range inst.Queue() {
			if e.Kind == runtime.Timer && e.State == s && e.Param == 1 {
				n++
			}
		}
		return n
	}
	a.Button(20, false)
	if got := timers(); got != 0 {
		t.Fatalf("release of another button: %d timers param 1, want 0", got)
	}
	a.Button(35, false)
	a.Button(35, false)
	if got := timers(); got != 1 {
		t.Fatalf("release: %d timers param 1, want 1", got)
	}
	if got := a.PressCount(); got != 0 {
		t.Fatalf("release recorded %d presses, want 0", got)
	}
}
