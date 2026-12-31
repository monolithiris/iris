// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop_test

import (
	"os"
	"path/filepath"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/workshop"
	"openwatch/internal/jamcodec"
)

// The synthetic Workshop rules go into a 20300 (schema C77F6403) at game struct +0x000 / +0x000 / GameSetup, encode, decode,
// and parsing the GameSetup compact text at +0x110 back into the tree gives every rule, event and action back.
func TestTheSyntheticArenaSetupTravelsIn20300(t *testing.T) {
	t.Parallel()
	_, s := syntheticArena(t)
	cat, _ := catalogue(t)
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	tr, err := workshop.TreeFromScript(names, s)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "data", "game_schemas_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := jamcodec.Load(raw)
	if err != nil {
		t.Fatal(err)
	}
	gs := tr.Setup()
	msg := jamcodec.Message{"+0x80": jamcodec.Message{"+0x0": jamcodec.Message{"+0x0": gs}}}
	body, err := schemas.Encode(0xC77F6403, 20300, msg)
	if err != nil {
		t.Fatal(err)
	}
	got, err := schemas.Decode(0xC77F6403, 20300, body, true)
	if err != nil {
		t.Fatal(err)
	}
	back, err := workshop.SetupTree(jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(got, "+0x80"), "+0x0"), "+0x0"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("20300 body %d bytes, %d rules", len(body), len(back.Rules))
	if len(back.Rules) != len(tr.Rules) {
		t.Fatalf("%d rules back, sent %d", len(back.Rules), len(tr.Rules))
	}
	for i, r := range back.Rules {
		want := tr.Rules[i]
		if r.Event != want.Event || r.Name != want.Name || len(r.Actions) != len(want.Actions) || len(r.Conditions) != len(want.Conditions) {
			t.Fatalf("rule %d: got %+v / %d actions, sent %+v / %d actions", i, r.Event, len(r.Actions), want.Event, len(want.Actions))
		}
		for j, a := range r.Actions {
			if a.Index != want.Actions[j].Index {
				t.Errorf("rule %d action %d: index %d, sent %d", i, j, a.Index, want.Actions[j].Index)
			}
		}
	}
}
