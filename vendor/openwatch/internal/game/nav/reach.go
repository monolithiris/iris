// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"container/heap"
	"math"
)

// ReachLimit is the most voxels Reach looks at, as PathLimit is for a way.
const ReachLimit = PathLimit

// ReachSample is a walkable voxel's floor point and the metres of walk from Reach's start to it.
type ReachSample struct {
	Point  [3]float32
	Travel float32
}

type reachEntry struct {
	v    Voxel
	cost float32
}

type reachQueue []reachEntry

func (q reachQueue) Len() int           { return len(q) }
func (q reachQueue) Less(i, j int) bool { return q[i].cost < q[j].cost }
func (q reachQueue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *reachQueue) Push(x any)        { *q = append(*q, x.(reachEntry)) }
func (q *reachQueue) Pop() any {
	old := *q
	last := old[len(old)-1]
	*q = old[:len(old)-1]
	return last
}

// Roomy reports whether a walkable voxel is at least clearance metres off the walkable set's edge.
func (g *Grid) Roomy(v Voxel, clearance float32) bool {
	return !g.edge(v, int(math.Ceil(float64(clearance/VoxelXZ))))
}

// Reach is the part of the walkable set a walk from a place gets to within travel metres: one voxel in every everyVoxels along x
// and z, each no nearer the set's edge than clearance metres. The steps are search's (the eight level neighbours, a diagonal
// kept off a corner). None when the place stands on no walkable voxel (Nearest).
func (g *Grid) Reach(from [3]float32, travel, clearance float32, everyVoxels int) []ReachSample {
	start, ok := g.Nearest(from)
	if !ok || everyVoxels < 1 {
		return nil
	}
	reach := int(math.Ceil(float64(clearance / VoxelXZ)))
	best := map[Voxel]float32{start: 0}
	open := &reachQueue{{start, 0}}
	var out []ReachSample
	for open.Len() > 0 && len(best) < ReachLimit {
		n := heap.Pop(open).(reachEntry)
		if n.cost > best[n.v] {
			continue
		}
		if n.v.X%everyVoxels == 0 && n.v.Z%everyVoxels == 0 && !g.edge(n.v, reach) {
			out = append(out, ReachSample{Point: n.v.Point(), Travel: n.cost})
		}
		for dx := -1; dx <= 1; dx++ {
			for dz := -1; dz <= 1; dz++ {
				if dx == 0 && dz == 0 {
					continue
				}
				next, ok := g.step(n.v, dx, dz)
				if !ok {
					continue
				}
				length := VoxelXZ
				if dx != 0 && dz != 0 {
					if _, side := g.step(n.v, dx, 0); !side {
						continue
					}
					if _, side := g.step(n.v, 0, dz); !side {
						continue
					}
					length *= math.Sqrt2
				}
				cost := n.cost + length
				if cost > travel {
					continue
				}
				if known, seen := best[next]; !seen || cost < known {
					best[next] = cost
					heap.Push(open, reachEntry{next, cost})
				}
			}
		}
	}
	return out
}

// Extent is the box of the map's cells on the ground plane, as (x, z).
func (g *Grid) Extent() (low, high [2]float64) {
	low, high = [2]float64{math.Inf(1), math.Inf(1)}, [2]float64{math.Inf(-1), math.Inf(-1)}
	for _, cell := range g.cells {
		low = [2]float64{min(low[0], float64(cell.Min[0])), min(low[1], float64(cell.Min[2]))}
		high = [2]float64{max(high[0], float64(cell.Max[0])), max(high[1], float64(cell.Max[2]))}
	}
	return low, high
}
