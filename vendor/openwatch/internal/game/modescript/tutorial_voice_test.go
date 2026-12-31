// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// From main (tutorial_voice_test.go): the Tutorial's first step graph on the real data, with a host that says every line it is
// asked for at a fixed length and records each ask and each message by frame.

const (
	voiceFPS       = 62.5
	voiceEntity    = 0xD0000010
	tutorialPlayer = 0xC6B  // the mode entity's variable holding the player (0xB41 pos 32 to 40)
	tutorialPhase  = 0x1721 // the mode entity's phase variable
	tutorialLook   = 0x0B55 // the step graph of the first phase
	voicePlayer    = 0x0B000001
)

type spoken struct {
	frame   int
	what    uint64
	speaker uint32
}

type voiceRig struct {
	frame  int
	length float64
	refuse map[uint64]bool // stimuli it says no line of
	asks   []spoken
	sent   []spoken // the messages to entities, by frame
}

// runLook runs 0xB55 on the mode entity, as 0xB41 begins it at phase 1 with the player in 0xC6B, for seconds.
func runLook(t *testing.T, h *voiceRig, seconds float64) {
	t.Helper()
	r, err := Start(Config{Names: scripttest.Names(), Graphs: scripttest.Graphs(t), Mode: guidname.ModeHybrid, Entity: voiceEntity,
		Speak: func(s nodes.Speech) (float64, bool) {
			h.asks = append(h.asks, spoken{h.frame, s.Stimulus, s.Speaker})
			if h.refuse[s.Stimulus] {
				return 0, false
			}
			return h.length, true
		},
		Deliver: func(target uint32, message uint64, params *runtime.Params, sender uint32) bool {
			h.sent = append(h.sent, spoken{h.frame, message, target})
			return true
		}})
	if err != nil {
		t.Fatal(err)
	}
	r.Comp.EntityVar(tutorialPlayer, true).SetBase(expr.Entity{ID: voicePlayer})
	r.Comp.EntityVar(tutorialPhase, true).SetBase(1)
	if _, err := r.Comp.Create(r.Comp.Graphs().Graph(tutorialLook), 2, nil, -1, nil, true); err != nil {
		t.Fatal(err)
	}
	for end := int(seconds * voiceFPS); h.frame < end; h.frame++ {
		r.Step(h.frame)
	}
}

// From main: the intro. 0.1 s into phase 1 the step graph sends the player its cutscene (0x604: the animated camera of 0xB40
// pos 543, 13.2 s, then its fade, pos 564); at 13.5 s Athena speaks 0x4A1 on the mode entity and each line after it follows the
// one before by its length and the state's half second (m_wait): 0x4A2, then 0x4AC, whose begin spawns the guide 1.5 s in.
func TestTheTutorialIntroPlaysTheCutsceneThenAthenasLinesOneAfterAnother(t *testing.T) {
	t.Parallel()
	h := &voiceRig{length: 2}
	runLook(t, h, 22)
	cutscene := slices.IndexFunc(h.sent, func(s spoken) bool { return s.what == guidname.MessageTutorialCutscene })
	if cutscene < 0 || h.sent[cutscene].speaker != voicePlayer {
		t.Fatalf("no cutscene message 604 to the player: %v", h.sent)
	}
	if f := h.sent[cutscene].frame; f < 5 || f > 8 {
		t.Errorf("the cutscene went at frame %d, want 0.1 s in", f)
	}
	want := []struct {
		stimulus uint64
		at       float64
	}{{guidname.VoiceTutorialAthenaHello, 13.5}, {guidname.VoiceTutorialAthenaGuiding, 16.0}, {guidname.VoiceTutorialAthenaWhereIsShe, 18.5}}
	if len(h.asks) < len(want) {
		t.Fatalf("asks %v, want at least %d", h.asks, len(want))
	}
	for i, w := range want {
		got := h.asks[i]
		if got.what != w.stimulus || got.speaker != voiceEntity {
			t.Errorf("ask %d is %#x by %08X, want %#x by the mode entity", i, got.what, got.speaker, w.stimulus)
		}
		if at := float64(got.frame) / voiceFPS; at < w.at-0.1 || at > w.at+0.1 {
			t.Errorf("line %#x was asked at %.2f s, want %.2f s", w.stimulus, at, w.at)
		}
	}
}

// From main: a line nobody says (a stimulus no set answers) does not hold the steps up: the state ends after its half second and
// the next line comes.
func TestALineNotSaidEndsAfterTheStatesOwnWait(t *testing.T) {
	t.Parallel()
	h := &voiceRig{length: 2, refuse: map[uint64]bool{guidname.VoiceTutorialAthenaHello: true}}
	runLook(t, h, 16)
	at := map[uint64]int{}
	for _, a := range h.asks {
		if _, seen := at[a.what]; !seen {
			at[a.what] = a.frame
		}
	}
	first, second := at[guidname.VoiceTutorialAthenaHello], at[guidname.VoiceTutorialAthenaGuiding]
	if second == 0 || float64(second-first)/voiceFPS > 0.6 || second <= first {
		t.Errorf("0x4A2 came %d frames after the unsaid 0x4A1, want a half second", second-first)
	}
}
