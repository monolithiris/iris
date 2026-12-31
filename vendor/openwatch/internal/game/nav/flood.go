// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"container/heap"
	"math"
)

// Reached is a walkable voxel a flood got to, and the metres walked to it.
type Reached struct {
	V      Voxel
	Metres float32
}

// FloodEvery is the voxels along x and z between the voxels a flood gives: 2 m.
const FloodEvery = 8

// Flood is the walkable voxels joined to a position within the metres of walking, one in FloodEvery along each of x and z, nearest first.
// A way (TowardFrom) reaches them, as a voxel Nearest picks by its distance alone may be on a floor over or under, or behind a wall. A
// bridge's gap counts as a walkable set's step, as in a way's search. Empty when the position stands on no walkable voxel. The server's
// choice, for the bots' posts (match.teamPlan).
func (g *Grid) Flood(from [3]float32, most float32, bridge Bridge) []Reached {
	start, ok := g.nearestAny(from)
	if !ok {
		return nil
	}
	limit := float64(most / VoxelXZ)
	first := &pathNode{v: start}
	nodes := map[Voxel]*pathNode{start: first}
	open := &openList{first}
	var out []Reached
	for open.Len() > 0 && len(nodes) < PathLimit {
		n := heap.Pop(open).(*pathNode)
		n.closed = true
		if n.v.X%FloodEvery == 0 && n.v.Z%FloodEvery == 0 {
			out = append(out, Reached{n.v, float32(n.g) * VoxelXZ})
		}
		for dx := -1; dx <= 1; dx++ {
			for dz := -1; dz <= 1; dz++ {
				if dx == 0 && dz == 0 {
					continue
				}
				next, ok := g.step(n.v, dx, dz)
				cost := 1.0
				if !ok {
					if bridge == nil {
						continue
					}
					w, cols, found := g.bridged(n.v, dx, dz, BridgeDrop, bridge)
					if !found {
						continue
					}
					next, cost = w, float64(cols)
				}
				if dx != 0 && dz != 0 {
					if ok {
						if _, a := g.step(n.v, dx, 0); !a {
							continue
						}
						if _, b := g.step(n.v, 0, dz); !b {
							continue
						}
					}
					cost *= math.Sqrt2
				}
				walked := n.g + cost
				if walked > limit {
					continue
				}
				m := nodes[next]
				if m == nil {
					m = &pathNode{v: next, g: math.Inf(1), index: -1}
					nodes[next] = m
				}
				if m.closed || walked >= m.g {
					continue
				}
				m.g, m.f, m.parent = walked, walked, n
				if m.index >= 0 && m.index < open.Len() && (*open)[m.index] == m {
					heap.Fix(open, m.index)
				} else {
					heap.Push(open, m)
				}
			}
		}
	}
	return out
}
