// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import "slices"

// BlobStats are the grid's blob count and their bytes in all (the golden's parse summary).
func (g *Grid) BlobStats() (count, bytes int) {
	for _, b := range g.blobs {
		bytes += b[1]
	}
	return len(g.blobs), bytes
}

// IslandSizes are the nodes of every island, by island.
func IslandSizes(g *Grid) map[int32]int { return g.islandSet().nodes }

// CellBlob is the index of the blob a cell reads.
func CellBlob(c *Cell) int { return c.blob }

// TacticalLookup is the tree walk's volume for a coarse cell; -1 for none.
func (g *Grid) TacticalLookup(cell [3]int16) int { return g.tactical.lookup(cell) }

// TacticalCounts are the map's volume count, its main islands and its island count.
func (g *Grid) TacticalCounts() (volumes int, main []int32, islands int32) {
	return g.tactical.n, g.tactical.main, g.tactical.islands
}

// RecountedIslands are the islands under the boxes found by a recount of the whole walkable set (findIslands), as the grid found
// them before it found them round the boxes alone.
func RecountedIslands(g *Grid, list []Box) *Islands {
	shut := newBoxes(list)
	return &Islands{g: g, s: g.findIslands(shut), shut: shut}
}

// CutFlooded is how many voxels the searches of IslandsAround took for the boxes.
func CutFlooded(g *Grid, list []Box) int {
	return g.IslandsAround(list).cut.flooded
}

// CutMarksClear reports whether every cut mark is 0, as each cut leaves them for the next.
func CutMarksClear(g *Grid) bool {
	for _, m := range g.cutMarks {
		if m != 0 {
			return false
		}
	}
	return true
}

// KeptCuts is how many cuts a grid keeps.
const KeptCuts = keptCuts

// CutOf is the cut the islands read, to tell a kept cut from one made again.
func CutOf(i *Islands) any { return i.cut }

// CutDepth is how many cuts the kept cut of the list was made from in turn (0: made whole).
func CutDepth(g *Grid, list []Box) int {
	if c := g.IslandsAround(list).cut; c != nil {
		return c.depth
	}
	return 0
}

// NearestClear is the nearest voxel clear lets a walker at p get to (TowardClear's start).
func (g *Grid) NearestClear(p [3]float32, clear Bridge, pure bool) (Voxel, bool) {
	return g.nearest(p, clear, pure)
}

// EachWalkableVoxel calls f with every walkable voxel.
func EachWalkableVoxel(g *Grid, f func(Voxel)) {
	g.eachWalkable(g.islandSet(), func(v Voxel, _ int32) { f(v) })
}

// stepNeighbours (the cut's walk before cutNeighbours, kept as its reference) calls f with each walkable voxel the walk's step joins to v either way: the voxel v steps to in each direction,
// and each voxel that steps to v (the step takes the same height first, so a step from v and the step back need not meet).
func (g *Grid) stepNeighbours(v Voxel, f func(Voxel)) {
	for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		if w, ok := g.step(v, d[0], d[1]); ok {
			f(w)
		}
		for _, dy := range [3]int{0, 1, -1} {
			u := Voxel{v.X - d[0], v.Y + dy, v.Z - d[1]}
			if !g.Walkable(u) {
				continue
			}
			if w, ok := g.step(u, d[0], d[1]); ok && w == v {
				f(u)
			}
		}
	}
}

// CutNeighboursDiffer is the first walkable voxel whose neighbours in the cut's table (islandSet.next) are not its
// stepNeighbours with a number, each once, in order, and how many voxels were compared; false when every one agrees.
func CutNeighboursDiffer(g *Grid) (Voxel, int, bool) {
	s := g.islandSet()
	var bad Voxel
	found, compared := false, 0
	g.eachWalkable(s, func(v Voxel, n int32) {
		if found {
			return
		}
		var want []int32
		g.stepNeighbours(v, func(w Voxel) {
			if m, ok := g.voxelNumber(s, w); ok && !slices.Contains(want, m) {
				want = append(want, m)
			}
		})
		compared++
		if !slices.Equal(want, s.next[s.at[n]:s.at[n+1]]) {
			bad, found = v, true
		}
	})
	return bad, compared, found
}
