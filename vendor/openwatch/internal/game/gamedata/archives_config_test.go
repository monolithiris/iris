// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gamedata_test

import (
	"os"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/data"
)

// This checks installed resources, not a running game. Keep it opt-in so the
// portable synthetic suite never needs game data or rebuilds a private cache.
func TestInstalledArchivesMissionConfigurationClosure(t *testing.T) {
	if os.Getenv("OPENWATCH_TEST_GAME") == "" {
		t.Skip("set OPENWATCH_TEST_GAME to inspect local game data")
	}
	store := gamedatatest.Graphs(t)
	record, ok := store.Record(0x0308000000000001)
	if !ok || record.Class != "STUAIMission" {
		t.Fatal("placed mission configuration record is absent")
	}
	for field, index := range map[string]int{"m_missionCommonScript": 0x197B, "m_missionSpecificScript": 0x194D, "m_missionFlowScript": 0x1954} {
		configured := data.Obj(record.Fields[field])
		if data.GUID(configured["m_graph"]) != uint64(index)|0x0580000000000000 || store.Graph(index) == nil {
			t.Fatalf("configured field %s lost graph %04X", field, index)
		}
	}
	loader := store.Graph(0x19A3)
	if loader == nil || len(loader.Nodes) != 6 {
		t.Fatal("native entry graph was replaced or lost")
	}
	objectives := store.Graph(0x1954)
	cards := 0
	for _, node := range objectives.Nodes {
		if node != nil && node.Class == "STUStatescriptStateAIMissionFlowObjective" {
			cards++
		}
	}
	if cards != 7 {
		t.Fatalf("configured objective chain has %d cards, want 7", cards)
	}
	for _, placed := range store.Placed(0x0800000000000AFE) {
		if placed.Index != 1750 {
			continue
		}
		for _, item := range placed.EntitySchema {
			entry := data.Obj(item)
			value := data.Obj(entry["m_value"])
			if data.GUID(entry["m_decl"]) == 0x0D8000000000464B && data.GUID(value["m_mission"]) == record.GUID {
				return
			}
		}
		t.Fatal("placed loader lost its mission definition override")
	}
	t.Fatal("placed mission loader is absent")
}
