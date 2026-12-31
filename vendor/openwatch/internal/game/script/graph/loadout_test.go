// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
)

// Catches: a loadout record's texture not read, or a
// record of another class answering one.
func TestALoadoutRecordGivesItsTexture(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [], "bodies": {}, "records": {
		"0x0B90000000000010": {"$": "STULoadout", "m_texture": "0x0C3000000000ABCD"},
		"0x0F48000000000001": {"$": "STU_Other", "m_texture": "0x0C3000000000ABCD"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	r, ok := store.Record(guidname.LoadoutDeathBlossom)
	if !ok {
		t.Fatal("loadout record missing")
	}
	if tex, ok := r.LoadoutTexture(); !ok || tex != 0x0C3000000000ABCD {
		t.Errorf("loadout texture %#x %v, want 0x0C3000000000ABCD", tex, ok)
	}
	other, _ := store.Record(guidname.GameValueHealth)
	if _, ok := other.LoadoutTexture(); ok {
		t.Error("a record of another class answers a loadout texture")
	}
}

// Catches: the graph data without the install's loadout records (09E), so STUConfigVarGetLoadoutIcon answers Asset(0) for every ability.
func TestTheGraphDataHoldsTheLoadoutsTextures(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	loadouts, textured := 0, 0
	for _, r := range store.Records() {
		if tex, ok := r.LoadoutTexture(); ok {
			loadouts++
			if tex>>48&0xFFF != 0 {
				textured++
			}
		}
	}
	if loadouts < 100 || textured < loadouts/2 {
		t.Fatalf("%d loadout records, %d with a texture; want the install's (hundreds, most with a texture)", loadouts, textured)
	}
}

// Catches: STUConfigVarGetLoadoutInfo's loadout facts not read from the install's records (m_category, m_name, the m_tagFilters target
// tags), or read off a record of another class. The REWatch client's install test reads 40 ultimates and 42 loadouts with
// the tag 0D6:9CB out of 196.
func TestTheGraphDataHoldsTheLoadoutsFacts(t *testing.T) {
	t.Parallel()
	store := scripttest.Graphs(t)
	loadouts, ultimates, tagged, named := 0, 0, 0, 0
	for _, r := range store.Records() {
		category, name, tags, ok := r.Loadout()
		if !ok {
			continue
		}
		loadouts++
		if category == 3 {
			ultimates++
		}
		if name != 0 {
			named++
		}
		for _, tag := range tags {
			if tag == guidname.TagLoadoutTarget {
				tagged++
				break
			}
		}
	}
	t.Logf("%d loadouts, %d ultimates, %d with tag 0D6:9CB, %d named", loadouts, ultimates, tagged, named)
	if loadouts != 196 || ultimates != 40 || tagged != 42 || named < loadouts/2 {
		t.Fatalf("%d loadouts, %d ultimates, %d tagged, %d named; want 196, 40, 42 (the client's install test) and most named",
			loadouts, ultimates, tagged, named)
	}
	other, _ := graph.Parse([]byte(`{"graphs": [], "bodies": {}, "records": {
		"0x0F48000000000001": {"$": "STU_Other", "m_category": "3"}}}`))
	if r, ok := other.Record(guidname.GameValueHealth); !ok {
		t.Fatal("record missing")
	} else if _, _, _, ok := r.Loadout(); ok {
		t.Error("a record of another class answers loadout facts")
	}
}

func TestTheGraphPackResolvesLoadoutLogicalButtons(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[],"bodies":{},"records":{
        "0x0B90000000000001":{"$":"STULoadout","m_logicalButton":"0x0A90000000000078"},
        "0x0B90000000000002":{"$":"STULoadout","m_logicalButton":"0x0A90000000000079"},
        "0x0A90000000000078":{"$":"STUInputLogicalButton","m_logicalButton":37},
        "0x0A90000000000079":{"$":"STUInputLogicalButton","m_logicalButton":0}
    }}`))
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[uint64]int{0x0B90000000000001: 37, 0x0B90000000000002: 0} {
		if got := store.LoadoutButton(id); got != want {
			t.Errorf("button for %016X = %d, want %d", id, got, want)
		}
	}
	if got := store.LoadoutButton(0x0B90000000000003); got != -1 {
		t.Errorf("unknown loadout has button %d", got)
	}
}
