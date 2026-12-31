// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

import "testing"

type countedMapInstall struct {
	missionInstall
	calls  int
	spawns []Spawn
}

func (i *countedMapInstall) TeamSpawns(uint64, uint64) []Spawn {
	i.calls++
	return i.spawns
}

func TestFindReusesSpawnDataWithoutSharingItsSlice(t *testing.T) {
	const mapGUID, modeGUID = uint64(0x08000000000006FE), uint64(0x023000000000000F)
	install := &countedMapInstall{spawns: []Spawn{{Team: 0}}}
	maps := &GameMaps{
		install: install,
		listed: map[uint64]listedMap{
			mapGUID: {Modes: [][2]string{{"0x023000000000000F", "Uprising"}}},
		},
	}
	first, ok := maps.Find(mapGUID, modeGUID, "first", false, []int{4})
	if !ok {
		t.Fatal("first lookup failed")
	}
	first.Spawns[0].Team = 1
	install.spawns[0].Team = 2
	second, ok := maps.Find(mapGUID, modeGUID, "second", false, []int{2})
	if !ok || second.Spawns[0].Team != 0 || second.ModeName != "second" || second.TeamSizes[0] != 2 {
		t.Fatalf("second lookup: %+v, found %t", second, ok)
	}
	if install.calls != 1 {
		t.Fatalf("looked up spawns %d times, want 1", install.calls)
	}
}
