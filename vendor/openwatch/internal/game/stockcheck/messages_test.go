// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stockcheck

import (
	"testing"

	"openwatch/internal/game/comms"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
)

// golden20300 is the KR golden 20300 (w43s kr A, tick 1) in the fields the rules read.
func golden20300() jamcodec.Message {
	zeros := make([]any, 32)
	for i := range zeros {
		zeros[i] = uint64(0)
	}
	setup := jamcodec.Message{"+0xB0": uint64(guidname.ModeHybrid)}
	return jamcodec.Message{
		"+0x78": 1, "+0x4A8": uint64(guidname.MapKingsRow), "+0x4B4": zeros, "+0x500": uint64(16000),
		"+0x518": false, "+0x519": false,
		"+0x80": jamcodec.Message{"+0x0": jamcodec.Message{"+0x0": setup}},
	}
}

// Catches: an invalid 20300 world-setup message: +0x519 set (error 0x40137), +0x500 mismatching command frame length
// (error 0x4012D), or invalid map/mode GUIDs.
func TestCheckInstanceRefusesWhatTheStockHandlerRefuses(t *testing.T) {
	if err := CheckInstance(golden20300(), 16000); err != nil {
		t.Fatalf("KR golden 20300 refused: %v", err)
	}
	for name, edit := range map[string]func(jamcodec.Message){
		"+0x519 set": func(m jamcodec.Message) { m["+0x519"] = true },
		"quanta":     func(m jamcodec.Message) { m["+0x500"] = uint64(33333) },
		"no map":     func(m jamcodec.Message) { delete(m, "+0x4A8") },
		"map type":   func(m jamcodec.Message) { m["+0x4A8"] = uint64(0x02300000000000D4) },
		"mode type": func(m jamcodec.Message) {
			m["+0x80"] = jamcodec.Message{"+0x0": jamcodec.Message{"+0x0": jamcodec.Message{"+0xB0": uint64(guidname.CardCompetitiveSeason32OpenQueue)}}}
		},
		"content key": func(m jamcodec.Message) { m["+0x4B4"].([]any)[3] = uint64(1) },
	} {
		m := golden20300()
		edit(m)
		if CheckInstance(m, 16000) == nil {
			t.Errorf("%s passed", name)
		}
	}
}

// Catches: a 20308 whose card has a null account id (skipped by player card updates).
func TestCheckPlayerCardRefusesTheNullAccount(t *testing.T) {
	card := func(lo, hi uint64) jamcodec.Message {
		return jamcodec.Message{"+0x80": jamcodec.Message{"+0x0": jamcodec.Message{"+0x0": lo, "+0x8": hi}, "+0x40": "A"}}
	}
	if err := CheckPlayerCard(card(1, 0x0100000000000000)); err != nil {
		t.Fatalf("golden card refused: %v", err)
	}
	if CheckPlayerCard(card(0, 0)) == nil {
		t.Fatal("null account id passed")
	}
}

// Catches: an invalid 27500 voice-line message (missing stimulus GUID, speaker, line key, or unexpected exchange id).
func TestCheckVoiceLineFollowsTheStockDecision(t *testing.T) {
	good := func() jamcodec.Message {
		return comms.VoiceMessage(0xA0000101, 0, 0, guidname.VoiceRecallComplete, guidname.VoiceLineLetsTryThatAgain)
	}
	if err := CheckVoiceLine(good()); err != nil {
		t.Fatalf("golden line refused: %v", err)
	}
	for name, edit := range map[string]func(jamcodec.Message){
		"stimulus type": func(m jamcodec.Message) { m["+0x88"] = uint64(0x0840000000000084) },
		"no stimulus":   func(m jamcodec.Message) { m["+0x88"] = uint64(0) },
		"no speaker":    func(m jamcodec.Message) { m["+0x78"] = jamcodec.Message{"+0x0": uint32(0)} },
		"no key":        func(m jamcodec.Message) { m["+0x90"] = uint64(0) },
		"exchange":      func(m jamcodec.Message) { m["+0xA0"] = uint64(5) },
	} {
		m := good()
		edit(m)
		if CheckVoiceLine(m) == nil {
			t.Errorf("%s passed", name)
		}
	}
}
