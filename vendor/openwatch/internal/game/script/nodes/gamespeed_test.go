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

// The game speed state (the tutorial's 0xB59 pos 239) sends its on bit and its first frame while on, then its last: the frames
// it began and ended at plus its delay m_syncFrameCount, as the client's class writes them.
func TestTheGameSpeedSendsItsFrames(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 1, "states": [0], "entries": [], "nodes": [
		{"pos": 0, "class": "STUStatescriptStateScaleTime", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0, "server_only": 0,
		 "fields": {"m_isState": 1, "m_syncFrameCount": {"$": "STUConfigVarInt", "m_value": 2},
		 "m_fadeInFrameCount": {"$": "STUConfigVarInt", "m_value": 15}, "m_timeScalar": {"$": "STUConfigVarFloat", "m_value": 0.375}}}
		]}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for frame := 0; frame <= 10; frame++ {
		c.RunFrame(frame, nil)
	}
	s := inst.State(0)
	s.Begin(0)
	if got := s.H.Payload(); got["which"] != true || got["value"] != 12 {
		t.Fatalf("on at frame 10: %v, want on from frame 12", got)
	}
	for frame := 11; frame <= 40; frame++ {
		c.RunFrame(frame, nil)
	}
	s.End(true)
	if got := s.H.Payload(); got["which"] != false || got["value"] != 42 {
		t.Fatalf("off at frame 40: %v, want off from frame 42", got)
	}
}

// Control's round end (0xEC2 pos 149: delay m_syncFrameCount 15, ramp in m_fadeInFrameCount 15, ramp out m_fadeOutFrameCount 0, speed the synced
// #8956) on the mode entity, whose frames count from the match's making: the payload's ticks are the clients' (the server's
// ticks, ClockOffset), and the speed is 1 until the delay, falls over the ramp to the data's speed, holds it while the state
// is on and is 1 again once it ends.
func TestTheControlRoundEndSlowMotionReachesTheClientsClock(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 1, "states": [0], "entries": [], "nodes": [
		{"pos": 0, "class": "STUStatescriptStateScaleTime", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0, "server_only": 0,
		 "fields": {"m_isState": 1, "m_syncFrameCount": {"$": "STUConfigVarInt", "m_value": 15},
		 "m_fadeOutFrameCount": {"$": "STUConfigVarInt", "m_value": 0},
		 "m_fadeInFrameCount": {"$": "STUConfigVarInt", "m_value": 15}, "m_timeScalar": {"$": "STUConfigVarFloat", "m_value": 0.3}}}
		]}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	c.ClockOffset = 50000 // the server's tick minus the mode graph's frame
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for frame := 0; frame <= 100; frame++ {
		c.RunFrame(frame, nil)
	}
	s := inst.State(0)
	s.Begin(0)
	if got := s.H.Payload(); got["which"] != true || got["value"] != 50115 {
		t.Fatalf("on at frame 100: %v, want on from the client's tick 50115", got)
	}
	near := func(a, b float64) bool { return a-b < 1e-5 && b-a < 1e-5 }
	for frame, want := range map[int]float64{50100: 1, 50114: 1, 50115: 1, 50122: 1 - 0.7*7/15.0, 50130: 0.3, 50200: 0.3} {
		if got := nodes.Speed(c, frame); !near(got, want) {
			t.Errorf("speed at frame %d %.4f, want %.4f", frame, got, want)
		}
	}
	for frame := 101; frame <= 300; frame++ {
		c.RunFrame(frame, nil)
	}
	s.End(true)
	if got := s.H.Payload(); got["which"] != false || got["value"] != 50315 {
		t.Fatalf("off at frame 300: %v, want off from the client's tick 50315", got)
	}
	// the client's end is the exit plus the delay: slow until then, 1 from it (no ramp out)
	if got := nodes.Speed(c, 50314); !near(got, 0.3) {
		t.Errorf("speed before the end's delay ran out %.4f, want 0.3", got)
	}
	if got := nodes.Speed(c, 50315); got != 1 {
		t.Errorf("speed after the end %.4f, want 1", got)
	}
}

// The reducer over two entries: each 1 - (1 - speed) * f, f rising over the ramp in and falling over the ramp out
// (0 past it), the entries multiplied; an entry before its begin or with no end yet holds.
func TestGameSpeedListReducesAsTheClient(t *testing.T) {
	a := &runtime.SpeedEntry{Speed: 0.5, Begin: 100, BeginIn: 110, End: 200, EndOut: 220}
	b := &runtime.SpeedEntry{Speed: 0.25, Begin: 150, BeginIn: 150}
	list := []*runtime.SpeedEntry{a, b}
	for frame, want := range map[int]float32{99: 1, 100: 1, 105: 0.75, 110: 0.5, 149: 0.5, 150: 0.125, 199: 0.125,
		200: 0.125, 210: 0.75 * 0.25, 219: (1 - 0.5*0.05) * 0.25, 220: 0.25, 400: 0.25} {
		if got := nodes.SpeedOf(list, frame); got-want > 1e-6 || want-got > 1e-6 {
			t.Errorf("speed at frame %d %.5f, want %.5f", frame, got, want)
		}
	}
}
