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

// Catches: a VoiceLine state with neither a delay (m_preWait) nor a wait (m_wait) stayed on for ever; the stock update
// reads both through with the default 0, so it ends a frame on like one with both at 0.
func TestAVoiceLineWithoutDelayOrWaitEndsAFrameOn(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 1, "states": [0], "entries": [], "nodes": [
		{"pos": 0, "class": "STUStatescriptStateVoiceStimulus", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0, "server_only": 0,
		 "fields": {}}
		]}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	s := inst.State(0)
	s.Begin(0)
	for frame := 1; frame <= 3; frame++ {
		c.RunFrame(frame, nil)
	}
	if s.Active {
		t.Fatal("a VoiceLine without delay or wait is still on 3 frames after its begin, want it ended a frame on")
	}
}

// Catches: a VoiceLine whose stimulus is a literal naming none (Sigma's 0x1D02 n79) ending 2 frames after its begin; the
// recording server and the client keep it on in all 44 keys that begin it.
func TestAVoiceLineWithALiteralNullStimulusStaysOn(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 1, "states": [0], "entries": [], "nodes": [
		{"pos": 0, "class": "STUStatescriptStateVoiceStimulus", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0, "server_only": 0,
		 "fields": {"m_stimulus": {"$": "STUConfigVarVoiceStimulus", "m_resourceKey": null, "m_voiceStimulus": null}}}
		]}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	s := inst.State(0)
	s.Begin(0)
	for frame := 1; frame <= 60; frame++ {
		c.RunFrame(frame, nil)
	}
	if !s.Active {
		t.Fatal("a VoiceLine with a literal null stimulus ended, want it on until its parent ends it")
	}
}

// lineWorld is a TimedSpeaker whose every line lasts seconds.
type lineWorld struct {
	runtime.BaseWorld
	seconds float64
	asks    int
}

func (w *lineWorld) Speak(s nodes.Speech) { w.SpeakFor(s) }
func (w *lineWorld) SpeakFor(nodes.Speech) (float64, bool) {
	w.asks++
	return w.seconds, true
}

// Catches: a VoiceLine whose line was said ending at its delay + wait (0.5 s) before the line is over (the Tutorial's opening
// lines cut each other, live w131): the client's timer 1 ends it round(length*1000) + round(m_wait*1000) ms after the ask
func TestAVoiceLineLastsItsLinesLengthPlusItsWait(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 1, "states": [0], "entries": [], "nodes": [
		{"pos": 0, "class": "STUStatescriptStateVoiceStimulus", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0, "server_only": 0,
		 "fields": {"m_stimulus": {"$": "STUConfigVarVoiceStimulus", "m_resourceKey": null, "m_voiceStimulus": "0x0EE0000000000001"},
		   "m_wait": {"$": "STUConfigVarFloat", "m_value": 0.5}}}
		]}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	w := &lineWorld{seconds: 2}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	s := inst.State(0)
	s.Begin(0)
	ended := -1
	for frame := 1; frame <= 200 && ended < 0; frame++ {
		c.RunFrame(frame, nil)
		if !s.Active {
			ended = frame
		}
	}
	if w.asks != 1 {
		t.Fatalf("%d asks, want 1", w.asks)
	}
	// begun between frames: the late pass asks at frame 1's clock (16 ms), the finish of the late pass 2.5 s on ends the
	// state at the next frame's start
	if ms := ended * c.FrameMS; ended < 0 || ms < 2500 || ms > 2500+3*c.FrameMS {
		t.Fatalf("ended at frame %d (%d ms), want 2.5 s after the begin (line 2 s + wait 0.5 s)", ended, ended*c.FrameMS)
	}
}
