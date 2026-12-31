// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import "testing"

// brickVoxel is the voxel of a brickGrid at a place in its brick.
func brickVoxel(t *testing.T, g *Grid, x, y, z int) Voxel {
	t.Helper()
	low := VoxelOf([3]float32{0.125, 0.004, 0.125})
	v := Voxel{low.X + x, low.Y + y, low.Z + z}
	if !g.Walkable(v) {
		t.Fatalf("the voxel %v is not walkable", v)
	}
	return v
}

// Catches: a drop given up at its first landing. The first floor below may lie under the floor the walker is on, where the bridge refuses
// it; the walker drops at that floor's edge, farther out (Hanamura's and Ilios's spawn rooms, whose bots stood at the edge).
func TestADropLandsPastTheFloorItStartsFrom(t *testing.T) {
	g := brickGrid(t, [][3]int{{0, 3, 0}, {2, 0, 0}, {3, 0, 0}})
	from, under, past := brickVoxel(t, g, 0, 3, 0), brickVoxel(t, g, 2, 0, 0), brickVoxel(t, g, 3, 0, 0)
	pastEdge := func(a, b [3]float32) bool { return b != under.Point() }
	if w, cols, ok := g.bridged(from, 1, 0, 3, pastEdge); !ok || w != past || cols != 3 {
		t.Errorf("the drop lands at %v over %d columns (%v), want %v over 3", w, cols, ok, past)
	}
	if w, _, ok := g.bridged(from, 1, 0, 3, func(a, b [3]float32) bool { return false }); ok {
		t.Errorf("a drop the bridge refuses everywhere lands at %v", w)
	}
}

// Catches: a walker led back to where an earlier one gave up. The first starts in a pit with no way to the goal, and the search keeps the
// pit's near end as the nearest place to it; the second stands nearer the goal, above the pit, and went down into it (Lijiang: back to the
// spawn).
func TestARememberedDeadEndIsNotFollowedAwayFromTheGoal(t *testing.T) {
	g := brickGrid(t, [][3]int{{0, 0, 0}, {0, 0, 1}, {2, 2, 1}, {3, 1, 3}})
	start, pit := brickVoxel(t, g, 0, 0, 0).Point(), brickVoxel(t, g, 0, 0, 1).Point()
	above, goal := brickVoxel(t, g, 2, 2, 1).Point(), brickVoxel(t, g, 3, 1, 3).Point()
	down := func(a, b [3]float32) bool { return b == pit }
	if way, ok := g.TowardRuled(start, goal, 0, down, nil, nil, nil, standIn); !ok || way[len(way)-1] != pit {
		t.Fatalf("the first walker's way %v (%v) does not end in the pit", way, ok)
	}
	if way, ok := g.TowardRuled(above, goal, 0, down, nil, nil, nil, standIn); ok && way[len(way)-1] == pit {
		t.Errorf("the way %v leads into the pit", way)
	}
}

// Catches: a walker that stands where the way fell short, with every search of the whole set made again for it.
func TestAWalkerAtARememberedDeadEndStaysOnIt(t *testing.T) {
	g := brickGrid(t, [][3]int{{0, 0, 0}, {0, 0, 1}, {3, 1, 3}})
	start, end, goal := brickVoxel(t, g, 0, 0, 0).Point(), brickVoxel(t, g, 0, 0, 1).Point(), brickVoxel(t, g, 3, 1, 3).Point()
	asked := 0
	none := func(a, b [3]float32) bool { asked++; return false }
	if way, ok := g.TowardRuled(start, goal, 0, none, nil, nil, nil, standIn); !ok || way[len(way)-1] != end {
		t.Fatalf("the way %v (%v) does not end at %v", way, ok, end)
	}
	asked = 0
	if way, ok := g.TowardRuled(end, goal, 0, none, nil, nil, nil, standIn); !ok || way[len(way)-1] != end || asked != 0 {
		t.Errorf("from its end the way is %v (%v) after %d asks across gaps, want its end after none", way, ok, asked)
	}
}

// Catches: a match's bots led to where another match's walker gave up on the same map, so a match plays differently after another one.
func TestAMatchDoesNotFollowAnothersDeadEnd(t *testing.T) {
	g := brickGrid(t, [][3]int{{0, 0, 0}, {0, 0, 1}, {3, 1, 3}})
	start, end, goal := brickVoxel(t, g, 0, 0, 0).Point(), brickVoxel(t, g, 0, 0, 1).Point(), brickVoxel(t, g, 3, 1, 3).Point()
	none := func(a, b [3]float32) bool { return false }
	ends := func(from [3]float32, kept *Ends) bool {
		way, ok := g.TowardRuled(from, goal, 0, none, nil, nil, nil, Rules{Leaps: StandInLeaps, Ends: kept})
		return ok && way[len(way)-1] == end
	}
	var one, other Ends
	if !ends(start, &one) || !ends(end, &one) {
		t.Fatal("a match's own dead end is not kept")
	}
	if ends(end, &other) {
		t.Error("a walker follows the dead end another match's walker found")
	}
}
