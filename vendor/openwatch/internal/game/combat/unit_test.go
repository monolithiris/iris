// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat_test

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/codecs"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/statescript"
)

// Regression: a 25005 combat notice reaches 1FC0 only if the Practice Range's
// game-mode graph has actually started 0CB6. The client does not run a
// server-created graph's non-client-only Entries, so simply listing 13C0 with
// an active remote scoreboard sender is insufficient.
// Catches: no kill notices on the client, as the Practice Range's mode frame does not start the elimination graph (test rule 2: the client's own graph entries; rule 3: the E2E test does not decode this frame's content).
func TestPracticeRangeModeFrameStartsTheEliminationUI(t *testing.T) {
	store := scripttest.Graphs(t)
	table, err := codecs.Load(scripttest.FindData(t))
	if err != nil {
		t.Fatal(err)
	}
	encoder := &statescript.Encoder{Codecs: table}
	full, err := combat.ModeFrame(encoder, store, guidname.ModePracticeRange, nil, 70)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := full.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	r := bits.NewReader(raw)
	if r.Bit() || !r.Bit() || r.Bit() || r.VarB() != 70 {
		t.Fatal("the mode's first frame is not an owner full frame at CmFD 70")
	}
	if r.WU16() != 1 || r.Bits(16) != 0x13C0 || r.Bit() || r.Bit() || r.Bit() || r.Bit() {
		t.Fatal("owner frame did not create 13C0 at instance 1")
	}
	if r.WU16() != 1 || r.Bits(16) != 0x0CB6 || r.Bit() || r.Bit() || !r.Bit() || r.VarB() != 1 || r.VarB() != 21 || r.Bit() {
		t.Fatal("UI graph 0CB6 was not parented to 13C0 state 21")
	}
	if r.WU16() != 0 || r.Bit() {
		t.Fatal("unexpected additional graph instances or entity variables")
	}
	mode := store.Graph(0x13C0)
	for range mode.PresenceVars() {
		if r.Bit() {
			t.Fatal("unexpected mode variable")
		}
	}
	if r.Bit() {
		t.Fatal("unexpected mode extra variables")
	}
	scoreboard, startedUI := false, false
	for _, node := range mode.OwnerStates() {
		active := r.Bit()
		switch node.State {
		case 6:
			scoreboard = active
			if !active || r.Bit() {
				t.Fatal("scoreboard sender is not active")
			}
		case 21:
			startedUI = active
			if !active || r.WU16() != 2 || r.Bit() {
				t.Fatal("subscript state does not name UI child 2")
			}
		default:
			if active {
				t.Fatalf("unexpected active mode state %d", node.State)
			}
		}
	}
	if !scoreboard || !startedUI || r.Bits(2) != 3 {
		t.Fatal("mode state or event terminator missing")
	}
	ui := store.Graph(0x0CB6)
	if !ui.GraphRefs()[0x1FC0] || !ui.GraphRefs()[0x0DEA] || !ui.Node(36).ClientOnly || !ui.Node(37).ClientOnly {
		t.Fatal("UI graph does not have the client-only elimination and kill-feed children")
	}
	for range ui.PresenceVars() {
		if r.Bit() {
			t.Fatal("unexpected UI variable")
		}
	}
	if r.Bit() {
		t.Fatal("unexpected UI extra variables")
	}
	for range ui.OwnerStates() {
		if r.Bit() {
			t.Fatal("unexpected active UI server-owned state")
		}
	}
	if r.Bits(2) != 3 || r.Bits(2) != 0 || r.Err() != nil || r.Pos() != full.Len() {
		t.Fatalf("UI full frame ended incorrectly at bit %d of %d: %v", r.Pos(), full.Len(), r.Err())
	}
}
