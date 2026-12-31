// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph_test

import (
	"slices"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
)

func TestAIBehaviorGraphsReadTheSelectedSlotInOrder(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[],"entities":{
		"0x0400000000000011":{"graphs":[{"graph":1}],"componentFields":{"STUAIBehaviorComponent":{
			"m_attackAreaBehaviors":{"m_behaviorScripts":[{"m_graph":"0x0580000000000340"}]},
			"m_pushPayloadBehaviors":{"m_behaviorScripts":[null,
				{"m_graph":"0x0580000000000B50"},
				{"m_graph":"0x0400000000001853"},
				{"m_graph":"0x05800000000006FE","m_overrides":[{"m_decl":"0x0D800000000009EA","m_value":{"$":"STUConfigVarInt","m_value":25}}]}],
				"m_globalValuesToSet":{"m_entries":[{"m_decl":"0x0D80000000001AED","m_value":{"$":"STUConfigVarFloat","m_value":0.6}}]}}}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	const controller = 0x0400000000000011
	entries, globals := store.AIBehaviorGraphs(controller, "m_pushPayloadBehaviors")
	if len(entries) != 2 || entries[0].Graph != 0xB50 || entries[1].Graph != 0x6FE {
		t.Fatalf("payload behavior graphs = %+v", entries)
	}
	if overrides := entries[1].Overrides; len(overrides) != 1 || data.GUID(data.Obj(overrides[0])["m_decl"]) != 0x0D800000000009EA {
		t.Fatalf("payload graph overrides = %v", overrides)
	}
	if len(globals) != 1 || data.GUID(data.Obj(globals[0])["m_decl"]) != 0x0D80000000001AED {
		t.Fatalf("payload globals = %v", globals)
	}
	if entries, globals := store.AIBehaviorGraphs(controller, "m_defendAreaBehaviors"); len(entries) != 0 || len(globals) != 0 {
		t.Fatalf("unconfigured slot returned entries %v and globals %v", entries, globals)
	}
}

func TestStockHeroControllersHaveModeBehaviorGraphs(t *testing.T) {
	store := gamedatatest.Graphs(t)
	const commonController = 0x0400000000001853
	for _, tc := range []struct {
		field string
		roots []int
	}{
		{"m_attackAreaBehaviors", []int{0x340, 0x778}},
		{"m_defendAreaBehaviors", []int{0x6D9, 0xC0E, 0xC11}},
		{"m_attackControlBehaviors", []int{0xBA7, 0x778}},
		{"m_defendControlBehaviors", []int{0xBA7, 0x6D9}},
		{"m_pushPayloadBehaviors", []int{0xB50, 0x6FE, 0x778}},
		{"m_stopPayloadBehaviors", []int{0xB5D, 0x6FE}},
		{"m_skirmishBehaviors", []int{0x6FE, 0xB6F}},
	} {
		entries, _ := store.AIBehaviorGraphs(commonController, tc.field)
		var got []int
		for _, entry := range entries {
			if store.Graph(entry.Graph) == nil {
				t.Fatalf("%s names an unreadable graph %X", tc.field, entry.Graph)
			}
			got = append(got, entry.Graph)
		}
		if !slices.Equal(got, tc.roots) {
			t.Fatalf("%s roots = %X, want %X", tc.field, got, tc.roots)
		}
	}
	const bastionController = 0x0400000000000D57
	entries, _ := store.AIBehaviorGraphs(bastionController, "m_attackAreaBehaviors")
	if len(entries) != 4 || entries[1].Graph != 0x83E {
		t.Fatalf("Bastion's attack area behavior graphs = %+v", entries)
	}
}
