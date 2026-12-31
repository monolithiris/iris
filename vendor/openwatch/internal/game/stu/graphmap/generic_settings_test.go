// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/data"
)

// Catches: the graph data without the records the server's combat reads that nothing in the install names by reference. The
// generic settings are found by their class: the AI's team pain, 0x0CA0000000000128 (STUGenericSettings_AITeamEnemyDamageKillData),
// was not kept, since the collector kept a hand-picked list of three settings. The crit infos (03B, GUIDs 0x05C0...) a
// definition's health component pairs with its hit volumes' part labels (m_critRegions) were not kept either: 0x1EBB pairs
// 0x0DA000000000000D with 0x05C0000000000015 (x2) and 0x0DA0000000000015 with 0x05C0000000000039 (x4). DATA (second decode: 054
// 0x128, 03B 0x15 and 0x39).
func TestTheGraphDataHoldsTheTeamPainSettingsAndTheCritInfos(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	pain, ok := store.Record(0x0CA0000000000128)
	if !ok || pain.Class != "STUGenericSettings_AITeamEnemyDamageKillData" {
		t.Fatalf("team pain settings %+v, held %v", pain, ok)
	}
	for field, want := range map[string]float64{"m_teamMaxPain": 2400, "m_teamPainDecayRate": 20, "m_teamKillPainBonus": 100, "m_teamKillTimeout": 90} {
		if got := data.Float(pain.Fields[field]); got != want {
			t.Errorf("%s = %v, want %v", field, got, want)
		}
	}
	for guid, want := range map[uint64]float64{0x05C0000000000015: 2, 0x05C0000000000039: 4} {
		r, ok := store.Record(guid)
		if !ok || r.Class != "STUCritInfo" || data.Float(r.Fields["m_damageMult"]) != want {
			t.Errorf("crit info %016X: %+v, held %v; want m_damageMult %v", guid, r, ok, want)
		}
	}
	definition, ok := store.Definition(0x0400000000001EBB)
	if !ok {
		t.Fatal("no definition 0x1EBB")
	}
	for _, region := range data.Lst(definition.ComponentField("STUHealthComponent", "m_critRegions")) {
		info := data.GUID(data.Obj(region)["m_critInfo"])
		if _, ok := store.Record(info); !ok {
			t.Errorf("0x1EBB's crit region %v names %016X, which the data does not hold", region, info)
		}
	}
	// every generic setting is kept, the hand-picked three among them
	n := 0
	for guid := range store.Records() {
		if guid>>48&0xFFF == 0xCA0 {
			n++
		}
	}
	if n < 50 {
		t.Errorf("%d generic settings held, want the install's 51", n)
	}
}
