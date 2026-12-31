// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package bots

import (
	"encoding/json"
	"testing"
)

// Catches: a spawner of one mode left out, or its number misread.
// Oracle: the table the test writes.
func TestPlantedIsEverySpawnerOfTheMap(t *testing.T) {
	var table Table
	if err := json.Unmarshal([]byte(`{"heroes": {"0x16E": {"name": "Training Bot"}}, "maps": {"0x0800000000000001": {"spawners": [
		{"hero": "0x16E", "team": 1, "identifier": null, "position": [1, 2, 3], "rotation": [0, 0, 0, 1]},
		{"hero": "0x16E", "identifier": "0x2A"}, {"hero": "0x16F", "identifier": 7}]}}}`), &table); err != nil {
		t.Fatal(err)
	}
	got := table.Planted(0x0800000000000001)
	want := []Planted{{Hero: 0x16E, Name: "Training Bot", Team: 1, Position: [3]float64{1, 2, 3}, Rotation: [4]float64{0, 0, 0, 1}},
		{Hero: 0x16E, Name: "Training Bot", Identifier: 0x2A}, {Hero: 0x16F}}
	if len(got) != len(want) {
		t.Fatalf("%d spawners, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("spawner %d is %+v, want %+v", i, got[i], want[i])
		}
	}
	if other := table.Planted(2); other != nil {
		t.Errorf("a map the table lacks has %v", other)
	}
}
