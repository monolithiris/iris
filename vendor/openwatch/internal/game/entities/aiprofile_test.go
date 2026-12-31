// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

func TestAMadeAIPawnAndItsControllerShareTheCreationDifficulty(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[],"entities":{
		"0x0400000000000010":{"graphs":[],"controller":"0x0400000000000011","components":[]},
		"0x0400000000000011":{"graphs":[],"components":[],"componentFields":{"STUAIBehaviorComponent":{
		"m_difficultyProfiles":[{"m_difficultyID":"0x0D80000000001960","m_tuning":"0x0B50000000000001"}]}}}},
		"records":{"0x0B50000000000001":{"$":"STUAITuning","m_valMap":{"$":"map","entries":[
		{"value":{"m_identifier":"0x0D80000000001961","m_val":10}}]}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	set := New(Config{Graphs: store, Names: scripttest.Names()}, 1)
	id, ok := set.MakeEntity(nodes.Making{Definition: 0x0400000000000010, Difficulty: 0x0D80000000001960})
	if !ok {
		t.Fatal("the authored body could not be made")
	}
	pawn := set.Get(id)
	if pawn.AIDifficulty != 0x0D80000000001960 || pawn.aiValues[0x0D80000000001961] != 10 {
		t.Fatalf("pawn difficulty/profile = %X/%v", pawn.AIDifficulty, pawn.aiValues)
	}
	for _, e := range set.list {
		if e.Pawn == id {
			world := &entityWorld{set: set, entity: e}
			if e.AIDifficulty != 0x0D80000000001960 || world.Setting(0x1961) != float64(10) {
				t.Fatalf("controller difficulty/profile = %X/%v", e.AIDifficulty, world.Setting(0x1961))
			}
			return
		}
	}
	t.Fatal("the pawn's controller was not created")
}
