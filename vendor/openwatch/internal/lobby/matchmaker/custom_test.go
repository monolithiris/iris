// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"path/filepath"
	"slices"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/testutil"
)

// headerInstall holds every map of the client's list, with spawn points in each mode, and names the source paths and event
// names of a few as their headers do (the rest have none).
type headerInstall struct{}

var (
	headerFiles = map[uint64]string{
		0x0800000000000891: `Maps\Paris\Paris - PvP`,
		0x0800000000000AF0: `Maps\LobbyMaps\Paris_Lobby_Final`,
		0x08000000000001D4: `Maps\Numbani\Numbani - PvP`,
		0x0800000000000751: `Maps\Numbani\Numbani_DoNotUse`,
	}
	headerEvents = map[uint64]string{0x08000000000006B1: "King's Row (Winter)"}
)

func (headerInstall) Has(uint64) bool              { return true }
func (headerInstall) Entered(uint64, uint64) []int { return nil }
func (headerInstall) EventName(g uint64) string    { return headerEvents[g] }
func (headerInstall) FileName(g uint64) string     { return headerFiles[g] }
func (headerInstall) TeamSpawns(uint64, uint64) []catalog.Spawn {
	return []catalog.Spawn{{Team: 0}, {Team: 1, Position: [3]float64{10, 0, 0}}}
}
func (headerInstall) FreeSpawns(uint64, uint64) []catalog.Spawn {
	return []catalog.Spawn{{Team: -1}, {Team: -1, Position: [3]float64{10, 0, 0}}}
}

// A custom game room's maps (23301) leave out a menu scene (Paris's lobby 0xAF0, a "Paris" in Hybrid) and an event variant with
// no name of its own (Numbani 0x751, a second "Numbani"), which the client's editor would show beside the real map, and keep the
// real maps and a variant that has its own name.
func TestACustomRoomLeavesOutMenuScenesAndNamelessVariants(t *testing.T) {
	data := testutil.DataDir(t)
	maps, err := catalog.LoadGameMaps(data, headerInstall{})
	if err != nil {
		t.Fatal(err)
	}
	rules, err := LoadRules(filepath.Join(data, "game_queues_174.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := &Matchmaker{maps: maps, rules: rules}
	hostable := m.CustomHostable()
	for g, want := range map[uint64]bool{
		0x0800000000000891: true, 0x08000000000001D4: true, 0x08000000000006B1: true,
		0x0800000000000AF0: false, 0x0800000000000751: false,
	} {
		if got := slices.Contains(hostable, g); got != want {
			t.Errorf("map %#x offered %v, want %v", g, got, want)
		}
	}
	for _, c := range m.CustomChoices() {
		if c.Map == 0x0800000000000AF0 || c.Map == 0x0800000000000751 {
			t.Errorf("a Workshop import can name map %#x (%s in %s)", c.Map, c.MapName, c.ModeName)
		}
	}
}
