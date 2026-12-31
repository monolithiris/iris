// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

import "testing"

type missionInstall struct{}

func (missionInstall) Has(uint64) bool                   { return true }
func (missionInstall) Entered(uint64, uint64) []int      { return []int{1} }
func (missionInstall) TeamSpawns(uint64, uint64) []Spawn { return []Spawn{{Team: 0}} }
func (missionInstall) FreeSpawns(uint64, uint64) []Spawn { return nil }
func (missionInstall) EventName(uint64) string           { return "" }
func (missionInstall) FileName(uint64) string            { return "" }

// Catches: a mode whose loading waits for its own script (GameModeReady, 0xD28 n86 for both) refused though the server runs it.
func TestUprisingIsHostedInBothItsModes(t *testing.T) {
	const world = uint64(0x08000000000006FE)
	m := &GameMaps{install: missionInstall{}, names: map[uint64]string{world: "King's Row (Archives)"}, listed: map[uint64]listedMap{world: {Modes: [][2]string{{"0x023000000000000F", "Uprising"}, {"0x023000000000001A", "Uprising"}}}}, lorder: []uint64{world}}
	for _, mode := range []uint64{0x023000000000000F, 0x023000000000001A} {
		if _, ok := m.Find(world, mode, "Uprising", false, []int{4}); !ok {
			t.Errorf("mode %X refused: %s", mode, m.WhyNotHosted(mode, "Uprising", false, []int{4}))
		}
	}
}
