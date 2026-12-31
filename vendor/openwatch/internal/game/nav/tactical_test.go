// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav_test

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: the map's tactical volumes unread (the navigation chunk's second block), the tree walked in another order than the
// client's, the authored main islands
// (m_mainIslandIDs) not the ones asked, or the volumes' visibility not joined by the path data's CRC. The three mission maps hold
// 228 / 291 / 126 volumes, main islands [0] / [5] / [1], 74 / 228 / 157 islands (DATA, the chunks 0x0DD000120000079F, 0AFE,
// 06FE). In the cell (-25, -1, -86) of map 0x79F two volumes overlap and the client's order answers 181 before 44; in (-136, -1, 2)
// of map 0x6FE it answers 16 before 15. Volume 0 of map 0x79F sees volume 1 by 0.85729885 and lists no entry for itself (the
// supplemental asset 0x0B5 0x7E).
func TestTheMissionMapsTacticalVolumesAreTheClients(t *testing.T) {
	library := searchLibrary(t)
	for _, m := range []struct {
		guid    uint64
		volumes int
		main    []int32
		islands int32
		cell    [3]int16
		first   int
	}{
		{guidname.MapRialtoArchives, 228, []int32{0}, 74, [3]int16{-25, -1, -86}, 181},
		{guidname.MapHavanaStormRising, 291, []int32{5}, 228, [3]int16{}, -2},
		{guidname.MapKingsRowArchives, 126, []int32{1}, 157, [3]int16{-136, -1, 2}, 16},
	} {
		g := library.NavigationNow(m.guid)
		if g == nil || !g.HasTactical() {
			t.Fatalf("map %X: no tactical volumes", m.guid)
		}
		volumes, main, islands := g.TacticalCounts()
		if volumes != m.volumes || !slices.Equal(main, m.main) || islands != m.islands {
			t.Errorf("map %X: %d volumes, main %v, %d islands; want %d, %v, %d", m.guid, volumes, main, islands, m.volumes, m.main, m.islands)
		}
		if m.first != -2 {
			if got := g.TacticalLookup(m.cell); got != m.first {
				t.Errorf("map %X: cell %v is in volume %d, want %d (the client's order)", m.guid, m.cell, got, m.first)
			}
		}
		for id := range volumes {
			if _, listed := g.Visibility(id, id); listed {
				t.Errorf("map %X: volume %d lists itself", m.guid, id)
				break
			}
		}
	}
	g := library.NavigationNow(guidname.MapRialtoArchives)
	if f, listed := g.Visibility(0, 1); !listed || f != 0.85729885 {
		t.Errorf("Retribution: volume 0 sees volume 1 by %v (%v), want 0.85729885 (the supplemental asset joined by its CRC)", f, listed)
	}
}

// Catches: the main island taken as the largest flood-filled island (the server's guess) instead of the island of the
// position's tactical volume being one of m_mainIslandIDs (the test STUConfigVarGetClosestMainIslandSurface makes,
// ). Retribution's main floor is on main island 0. On Storm Rising (main island [5]) a street at (55.875, 4.20, -63.875)
// is a flood island of 222 nodes, not the largest, and lies in volume 79 of island 5: it is on the main island.
func TestTheMainIslandIsTheAuthoredOne(t *testing.T) {
	library := searchLibrary(t)
	g := library.NavigationNow(guidname.MapRialtoArchives)
	floor := [3]float32{-39.875, -0.3458535, -85.375}
	v, ok := g.TacticalVolumeAt(floor)
	if !ok || v.Island != 0 || !g.OnMainIsland(floor) {
		t.Fatalf("Retribution's main floor: volume %+v (%v), want one of island 0, the authored main island", v, ok)
	}
	island, ok := g.IslandOf(floor)
	if !ok || !island.Main {
		t.Errorf("Retribution's main floor: island %+v (%v), want the main island", island, ok)
	}
	if g.MainIsland(1) || !g.MainIsland(0) {
		t.Error("Retribution: island 1 main or island 0 not")
	}
	storm := library.NavigationNow(guidname.MapHavanaStormRising)
	street := [3]float32{55.875, 4.2022424, -63.875}
	if island, ok := storm.IslandOf(street); !ok || !island.Main || island.Nodes != 222 {
		t.Errorf("Storm Rising's street: island %+v (%v), want the main island (volume 79, island 5) of 222 flood nodes", island, ok)
	}
}
