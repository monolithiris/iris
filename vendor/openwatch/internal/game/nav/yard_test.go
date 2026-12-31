// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav_test

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
)

// Catches: the final yard's heavy unit finding no way to the players, which would raise its move's search-failed event over and over: the
// OR14's controller 0x196C plays 0x06FE, whose n2 (AIMoveDesire) adds 20 to the envelope's outer radius #6297 on each m_onPathFindFailed
// (n5) and sets it back to #2538 = 30 on m_onPathFound (n6), so a unit whose searches fail settles ever farther off. Where Uprising's
// snapshot has them when the OR14 arrives (arrival-1498: the OR14 at -120.78 -1.23 14.76, the players put at the yard's goal, -65.89 -4.38
// -93.29), both stand on the main island of Uprising's map (0x06FE) and the way joins them under every rule the OR14's data gives: the
// drop of its body's 0x0D1D n110 (3 m) or 0x08B6 n20 (99 m), no jump, and 0x06FE n14's constraint (the cylinder of the distance to its
// target round the target, 2 m up and down, extra cost 30): so no search fails there, the event is not raised and the envelope stays 30 m.
func TestTheYardsHeavyUnitFindsItsWayToThePlayers(t *testing.T) {
	g := searchLibrary(t).NavigationNow(guidname.MapKingsRowArchives)
	if g == nil {
		t.Fatal("Uprising's map: no navigation")
	}
	or14, players := [3]float32{-120.78, -1.23, 14.76}, [3]float32{-65.89, -4.38, -93.29}
	for _, at := range [][3]float32{or14, players} {
		v, ok := g.Nearest(at)
		if island, on := g.VoxelIsland(v); !ok || !on || !island.Main {
			t.Fatalf("%v: voxel %v (%v) on %+v, want the main island", at, v, ok, island)
		}
	}
	reach := float32(math.Hypot(float64(or14[0]-players[0]), float64(or14[2]-players[2])))
	n14 := nav.Constraint{Center: players, Radius: reach, Height: 2, MaxExtra: 30}
	for _, rules := range []nav.Rules{
		{Leaps: nav.Leaps{Down: 3}}, {Leaps: nav.Leaps{Down: 99}},
		{Leaps: nav.Leaps{Down: 3}, Constraints: []nav.Constraint{n14}}, {Leaps: nav.Leaps{Down: 99}, Constraints: []nav.Constraint{n14}},
	} {
		if !reaches(g, or14, players, rules) {
			t.Errorf("under %+v the OR14's way does not reach the players", rules)
		}
	}
}
