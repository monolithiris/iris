// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"container/heap"
	"math"
)

// The search as it was before it was made fast, kept as the reference: TestSearchMatchesReference asks both the same and wants the
// same answer, bit for bit. Only the speed of the search may change.

// RefWalkable is Walkable read from the tree voxel by voxel, as the client does.
func (g *Grid) RefWalkable(v Voxel) bool {
	c := g.byKey[v.key()]
	if c == nil {
		return false
	}
	x, y, z := v.X&63, v.Y&63, v.Z&63
	bit := (x>>4)<<4 | (z>>4)<<2 | y>>4
	if c.top&(1<<uint(bit)) == 0 {
		return false
	}
	kx, ky, kz := (x>>2)&3, (y>>2)&3, (z>>2)&3
	brick := uint64(1) << uint(kx<<4|kz<<2|ky)
	voxel := uint64(1) << uint((x&3)<<4|(z&3)<<2|y&3)
	r := g.rd()
	masks := g.table(c, tableMasks)
	for _, item := range g.blockItems(c, bit) {
		if g.blockMask(c, item)&brick == 0 {
			continue
		}
		for _, leaf := range g.brickLeaves(c, item, kx, ky, kz) {
			if r.u64(masks+uint64(leaf&0x3FF)*8)&voxel != 0 {
				return true
			}
		}
	}
	return false
}

func (g *Grid) refStep(v Voxel, dx, dz int) (Voxel, bool) {
	for _, dy := range []int{0, 1, -1} {
		if w := (Voxel{v.X + dx, v.Y + dy, v.Z + dz}); g.RefWalkable(w) {
			return w, true
		}
	}
	return Voxel{}, false
}

// RefEdge is edge on the reference's lookups.
func (g *Grid) RefEdge(v Voxel, reach int) bool {
	for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		at := v
		for range reach {
			next, ok := g.refStep(at, d[0], d[1])
			if !ok {
				return true
			}
			at = next
		}
	}
	return false
}

func (g *Grid) refBridged(v Voxel, dx, dz int, bridge Bridge) (Voxel, int, bool) {
	for i := 2; i <= BridgeColumns; i++ {
		for dy := 1; dy >= -BridgeDrop; dy-- {
			w := Voxel{v.X + dx*i, v.Y + dy, v.Z + dz*i}
			if !g.RefWalkable(w) {
				continue
			}
			if bridge(v.Point(), w.Point()) {
				return w, i, true
			}
			if dy >= -1 {
				return Voxel{}, 0, false
			}
			break
		}
	}
	return Voxel{}, 0, false
}

func (g *Grid) refStraight(a, b Voxel, shut *boxes) bool {
	dx, dz := b.X-a.X, b.Z-a.Z
	n := max(abs(dx), abs(dz))
	if n == 0 {
		return true
	}
	at := a
	inside := shut.holds(a)
	for i := 1; i <= n; i++ {
		x := a.X + int(math.Round(float64(dx*i)/float64(n)))
		z := a.Z + int(math.Round(float64(dz*i)/float64(n)))
		next, ok := g.refStep(at, x-at.X, z-at.Z)
		if !ok || abs(x-at.X) > 1 || abs(z-at.Z) > 1 {
			return false
		}
		if held := shut.holds(next); held && !inside {
			return false
		} else if !held {
			inside = false
		}
		if x != at.X && z != at.Z {
			if _, s := g.refStep(at, x-at.X, 0); !s {
				return false
			}
			if _, s := g.refStep(at, 0, z-at.Z); !s {
				return false
			}
		}
		at = next
	}
	return abs(at.Y-b.Y) <= 1
}

// RefSearch is searchAround as it was.
func (g *Grid) RefSearch(start, goal Voxel, to [3]float32, clearance float32, partial bool, bridge Bridge, list []Box) ([][3]float32, bool) {
	shut := newBoxes(list)
	reach := int(math.Ceil(float64(clearance / VoxelXZ)))
	aim := goal.Point()
	h := func(p [3]float32) float32 { return length32(p, aim) }
	random := newPathRandom(start, goal)
	none := Rules{}
	nodes := map[Voxel]*pathNode{}
	first := &pathNode{v: start, f: float64(weighed(0, h(start.Point())))}
	nodes[start] = first
	open := &openList{first}
	var found *pathNode
	nearest := first
	for open.Len() > 0 && len(nodes) < PathLimit {
		n := heap.Pop(open).(*pathNode)
		n.closed = true
		if n.f-n.g < nearest.f-nearest.g {
			nearest = n
		}
		if n.v.X == goal.X && n.v.Z == goal.Z && abs(n.v.Y-goal.Y) <= 1 {
			found = n
			break
		}
		p := n.v.Point()
		e := p
		if n.parent != nil {
			e = middle(n.parent.v.Point(), p)
		}
		inside := shut.holds(n.v)
		for dx := -1; dx <= 1; dx++ {
			for dz := -1; dz <= 1; dz++ {
				if dx == 0 && dz == 0 {
					continue
				}
				next, ok := g.refStep(n.v, dx, dz)
				kind := stepWalk
				if !ok && bridge != nil {
					w, _, found := g.refBridged(n.v, dx, dz, bridge)
					if !found {
						continue
					}
					next, kind = w, stepGap
				} else if !ok {
					continue
				} else if dx != 0 && dz != 0 {
					if _, a := g.refStep(n.v, dx, 0); !a {
						continue
					}
					if _, b := g.refStep(n.v, 0, dz); !b {
						continue
					}
				}
				if !inside && shut.holds(next) {
					continue
				}
				m := nodes[next]
				if m == nil {
					m = &pathNode{v: next, g: math.Inf(1), index: -1}
					nodes[next] = m
				}
				if m.closed {
					continue
				}
				c := relaxation{e: e, p: p, c: next.Point(), at: next, edge: reach > 0 && g.RefEdge(next, reach), rules: &none, kind: kind, inside: inside}
				cost, mid := c.cost(&random)
				gNext := cost + float32(n.g)
				fNext := weighed(gNext, h(mid))
				if m.index >= 0 && m.index < open.Len() && (*open)[m.index] == m && float64(fNext) > m.f {
					continue
				}
				m.g, m.f, m.parent = float64(gNext), float64(fNext), n
				if m.index >= 0 && m.index < open.Len() && (*open)[m.index] == m {
					heap.Fix(open, m.index)
				} else {
					heap.Push(open, m)
				}
			}
		}
	}
	end := to
	if found == nil {
		if !partial || nearest == first {
			return nil, false
		}
		found, end = nearest, nearest.v.Point()
	}
	var cells []Voxel
	for n := found; n != nil; n = n.parent {
		cells = append(cells, n.v)
	}
	for i, j := 0, len(cells)-1; i < j; i, j = i+1, j-1 {
		cells[i], cells[j] = cells[j], cells[i]
	}
	var way [][3]float32
	at := 0
	for at < len(cells)-1 {
		next := at + 1
		for k := len(cells) - 1; k > at+1; k-- {
			if g.refStraight(cells[at], cells[k], shut) {
				next = k
				break
			}
		}
		if next < len(cells)-1 {
			way = append(way, cells[next].Point())
		}
		at = next
	}
	return append(way, end), true
}

// Search is searchAround for the tests outside the package.
func (g *Grid) Search(start, goal Voxel, to [3]float32, clearance float32, partial bool, bridge Bridge, list []Box) ([][3]float32, bool) {
	return g.searchAround(start, goal, to, clearance, partial, bridge, nil, newBoxes(list))
}

// EdgeKept is what the search reads for edge.
func (g *Grid) EdgeKept(v Voxel, reach int) bool { return g.edgesOf(reach).holds(g, v) }
