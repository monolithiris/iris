// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import "math/bits"

// The client's voxel path search (in mode 1, the only mode its two callers use: the ledge finder and the
// timed move's finder). It is an A* over the free volume's voxels in a window of 5 x 7 x 5 bricks (x, y, z) of 4 x 4 x 4
// voxels round the start's brick. A voxel's index in its brick is x<<4 | z<<2 | y, as the leaf
// masks have it.
//
// CODE, step by step:
// - a step goes to a neighbour of the 26: first the ones inside the brick that are free, in ascending index
// , then the
// ones in the bricks round it, in ascending index in their brick (the table's entry 512 + index, the column's two added);
// - its cost is 1000, 1414 or 1732 for one, two or three axes, the estimate 1000 times the voxel distance
// along the axes to the goal;
// - a node is new while its voxel is not open; an open one takes a lower total and keeps its place in the open list
// ; a closed voxel is not looked at again;
// - the open list is a binary heap on the total, ties not broken: a push sifts up while the parent's total is greater
// ; the pop moves the smaller child up to the bottom (the left one on a tie) and sifts the last entry up from
// there; it holds 2048 entries, a push past them is dropped;
// - the way back follows each node's parent until a node whose parent's index is 31: the client's mark for
// none, which a node with that index also matches.
//
// HYPOTHESES: a brick's voxels are one leaf, its free mask the voxels InVolume answers (the client keeps each leaf of the
// free volume apart, up to four in a brick, and loads a neighbour's leaves through the leaf links of, which this
// does not read); the start's two region checks pass.

const (
	searchHalfX, searchHalfY, searchHalfZ = 2, 3, 2
	searchSizeY, searchSizeZ              = 2*searchHalfY + 1, 2*searchHalfZ + 1
	searchSlots                           = (2*searchHalfX + 1) * searchSizeY * searchSizeZ
	searchHeap                            = 2048
	searchNoNode                          = 31
)

type voxelNode struct {
	voxel        uint8
	open, closed bool
	parentSlot   int
	parentNode   int
	self         int
	f, g         uint32
}

type voxelBrick struct {
	loaded       bool
	at           Voxel // the brick's first voxel
	mask         uint64
	open, closed uint64
	nodes        []voxelNode
}

type voxelEntry struct {
	f    uint32
	slot int
	node int
}

type voxelSearch struct {
	g      *Grid
	center Voxel // the start's brick, in bricks
	goal   Voxel
	bricks [searchSlots]voxelBrick
	heap   []voxelEntry
}

// SearchVoxels is the client's search from the start's voxel to the goal's: the voxels of the way, the start's first; false
// when no way joins them in the window, or either voxel is not in the free volume.
func (g *Grid) SearchVoxels(start, goal Voxel) ([]Voxel, bool) {
	if !g.InVolume(start) || !g.InVolume(goal) {
		return nil, false
	}
	s := &voxelSearch{g: g, center: Voxel{start.X >> 2, start.Y >> 2, start.Z >> 2}, goal: goal}
	goalSlot, ok := s.slotOf(Voxel{goal.X >> 2, goal.Y >> 2, goal.Z >> 2})
	if !ok {
		return nil, false
	}
	startSlot, _ := s.slotOf(s.center)
	s.load(startSlot)
	s.push(startSlot, localIndex(start), 2047, searchNoNode, s.estimate(start), 0)
	goalIndex := localIndex(goal)
	for len(s.heap) > 0 {
		top := s.heap[0]
		last := s.heap[len(s.heap)-1]
		s.heap = s.heap[:len(s.heap)-1]
		s.siftDown(last)
		b := &s.bricks[top.slot]
		n := &b.nodes[top.node]
		if top.slot == goalSlot && n.voxel == goalIndex {
			return s.wayBack(top), true
		}
		n.open, n.closed = false, true
		b.closed |= 1 << n.voxel
		b.open &^= 1 << n.voxel
		s.expand(top.slot, top.node)
	}
	return nil, false
}

func localIndex(v Voxel) uint8 { return uint8((v.X&3)<<4 | (v.Z&3)<<2 | v.Y&3) }

func (s *voxelSearch) slotOf(brick Voxel) (int, bool) {
	dx, dy, dz := brick.X-s.center.X, brick.Y-s.center.Y, brick.Z-s.center.Z
	if abs(dx) > searchHalfX || abs(dy) > searchHalfY || abs(dz) > searchHalfZ {
		return 0, false
	}
	return (dy + searchHalfY) + searchSizeY*((dz+searchHalfZ)+searchSizeZ*(dx+searchHalfX)), true
}

func (s *voxelSearch) brickOf(slot int) Voxel {
	dy := slot%searchSizeY - searchHalfY
	dz := slot/searchSizeY%searchSizeZ - searchHalfZ
	dx := slot/(searchSizeY*searchSizeZ) - searchHalfX
	return Voxel{s.center.X + dx, s.center.Y + dy, s.center.Z + dz}
}

func (s *voxelSearch) load(slot int) *voxelBrick {
	b := &s.bricks[slot]
	if b.loaded {
		return b
	}
	at := s.brickOf(slot)
	b.loaded, b.at = true, Voxel{at.X << 2, at.Y << 2, at.Z << 2}
	for i := range 64 {
		if s.g.InVolume(b.voxel(uint8(i))) {
			b.mask |= 1 << uint(i)
		}
	}
	return b
}

func (b *voxelBrick) voxel(i uint8) Voxel {
	return Voxel{b.at.X + int(i>>4), b.at.Y + int(i&3), b.at.Z + int(i>>2&3)}
}

func (s *voxelSearch) estimate(v Voxel) uint32 {
	return uint32(1000 * (abs(s.goal.X-v.X) + abs(s.goal.Y-v.Y) + abs(s.goal.Z-v.Z)))
}

// expand is over the neighbours of.
func (s *voxelSearch) expand(slot, node int) {
	b := &s.bricks[slot]
	i := b.nodes[node].voxel
	from := b.voxel(i)
	inside := neighboursInside(i) & b.mask
	for inside != 0 {
		t := uint8(bits.TrailingZeros64(inside))
		inside &= inside - 1
		s.step(slot, node, from, b.voxel(t), slot)
	}
	outside := neighboursOutside(i)
	for outside != 0 {
		t := uint8(bits.TrailingZeros64(outside))
		outside &= outside - 1
		to := wrapNeighbour(from, t)
		target, ok := s.slotOf(Voxel{to.X >> 2, to.Y >> 2, to.Z >> 2})
		if !ok {
			continue
		}
		s.step(slot, node, from, to, target)
	}
}

func (s *voxelSearch) step(slot, node int, from, to Voxel, target int) {
	b := s.load(target)
	t := localIndex(to)
	if b.closed&(1<<t) != 0 || b.mask&(1<<t) == 0 {
		return
	}
	axes := 0
	for _, d := range [3]int{to.X - from.X, to.Y - from.Y, to.Z - from.Z} {
		if d != 0 {
			axes++
		}
	}
	cost := [4]uint32{0, 1000, 1414, 1732}[axes]
	s.push(target, t, slot, node, s.estimate(to), s.bricks[slot].nodes[node].g+cost)
}

// push is with: a new node, or a better total for an open one.
func (s *voxelSearch) push(slot int, t uint8, parentSlot, parentNode int, h, g uint32) {
	b := s.load(slot)
	f := h + g
	if b.open&(1<<t) != 0 {
		for k := range b.nodes {
			n := &b.nodes[k]
			if !n.open || n.voxel != t {
				continue
			}
			if n.f <= f {
				return
			}
			n.parentSlot, n.parentNode, n.f, n.g = parentSlot, parentNode, f, g
			s.decrease(slot, k, f)
			return
		}
		return
	}
	k := len(b.nodes)
	b.nodes = append(b.nodes, voxelNode{voxel: t, open: true, parentSlot: parentSlot, parentNode: parentNode, self: k, f: f, g: g})
	b.open |= 1 << t
	if len(s.heap) < searchHeap {
		s.heap = append(s.heap, voxelEntry{})
		s.siftUp(len(s.heap)-1, voxelEntry{f, slot, k})
	}
}

func (s *voxelSearch) siftUp(i int, e voxelEntry) {
	for i > 0 {
		p := (i - 1) / 2
		if s.heap[p].f <= e.f {
			break
		}
		s.heap[i] = s.heap[p]
		i = p
	}
	s.heap[i] = e
}

// siftDown is the pop's: the hole at the top goes down by the smaller child to the bottom, then the last entry
// sifts up from there.
func (s *voxelSearch) siftDown(last voxelEntry) {
	if len(s.heap) == 0 {
		return
	}
	i, c := 0, 1
	for c < len(s.heap) {
		if c+1 < len(s.heap) && s.heap[c].f > s.heap[c+1].f {
			c++
		}
		s.heap[i] = s.heap[c]
		i, c = c, 2*c+1
	}
	s.siftUp(i, last)
}

func (s *voxelSearch) decrease(slot, node int, f uint32) {
	for i, e := range s.heap {
		if e.slot == slot && e.node == node {
			s.siftUp(i, voxelEntry{f, slot, node})
			return
		}
	}
}

func (s *voxelSearch) wayBack(top voxelEntry) []Voxel {
	var way []Voxel
	slot, node := top.slot, top.node
	for {
		b := &s.bricks[slot]
		n := &b.nodes[node]
		way = append(way, b.voxel(n.voxel))
		if n.parentNode == searchNoNode || n.parentSlot >= searchSlots {
			break
		}
		slot, node = n.parentSlot, n.parentNode
	}
	for i, j := 0, len(way)-1; i < j; i, j = i+1, j-1 {
		way[i], way[j] = way[j], way[i]
	}
	return way
}

// neighboursInside are the neighbours of voxel i inside its brick, the column's two included (the table and
// the mode-1 additions of).
func neighboursInside(i uint8) uint64 {
	var m uint64
	x, z, y := int(i>>4), int(i>>2&3), int(i&3)
	for dx := -1; dx <= 1; dx++ {
		for dz := -1; dz <= 1; dz++ {
			for dy := -1; dy <= 1; dy++ {
				nx, nz, ny := x+dx, z+dz, y+dy
				if dx == 0 && dz == 0 && dy == 0 || nx < 0 || nx > 3 || nz < 0 || nz > 3 || ny < 0 || ny > 3 {
					continue
				}
				m |= 1 << uint(nx<<4|nz<<2|ny)
			}
		}
	}
	return m
}

// neighboursOutside are the neighbours of voxel i in the bricks round its own, each as its index in its brick (the table's
// entry 512 + i and the mode-1 additions).
func neighboursOutside(i uint8) uint64 {
	var m uint64
	x, z, y := int(i>>4), int(i>>2&3), int(i&3)
	for dx := -1; dx <= 1; dx++ {
		for dz := -1; dz <= 1; dz++ {
			for dy := -1; dy <= 1; dy++ {
				nx, nz, ny := x+dx, z+dz, y+dy
				if nx >= 0 && nx <= 3 && nz >= 0 && nz <= 3 && ny >= 0 && ny <= 3 {
					continue
				}
				m |= 1 << uint((nx&3)<<4|(nz&3)<<2|ny&3)
			}
		}
	}
	return m
}

// wrapNeighbour is the voxel next to from whose index in its brick is t.
func wrapNeighbour(from Voxel, t uint8) Voxel {
	near := func(c, local int) int {
		for _, d := range [3]int{-1, 0, 1} {
			if (c+d)&3 == local {
				return c + d
			}
		}
		return c
	}
	return Voxel{near(from.X, int(t>>4)), near(from.Y, int(t&3)), near(from.Z, int(t>>2&3))}
}

// WayPoints is: the first voxel's middle, then the voxel each change of the step's direction ends in, and the last
// voxel, each its middle.
func WayPoints(way []Voxel) [][3]float32 {
	if len(way) == 0 {
		return nil
	}
	out := [][3]float32{voxelMiddle(way[0])}
	dir := func(a, b Voxel) [3]int { return [3]int{b.X - a.X, b.Y - a.Y, b.Z - a.Z} }
	last := [3]int{}
	if len(way) >= 2 {
		last = dir(way[0], way[1])
	}
	for i := 1; i < len(way); i++ {
		d := dir(way[i-1], way[i])
		if d != last || i == len(way)-1 {
			out = append(out, voxelMiddle(way[i]))
			last = d
		}
	}
	return out
}

// walkableLeaf is the walkable set's leaf whose mask holds the voxel; false for none.
func (g *Grid) walkableLeaf(v Voxel) (uint32, bool) {
	c := g.cellOf(v.key())
	if c == nil {
		return 0, false
	}
	x, y, z := v.X&63, v.Y&63, v.Z&63
	bit := (x>>4)<<4 | (z>>4)<<2 | y>>4
	if c.top&(1<<uint(bit)) == 0 {
		return 0, false
	}
	kx, ky, kz := (x>>2)&3, (y>>2)&3, (z>>2)&3
	voxel := uint64(1) << uint((x&3)<<4|(z&3)<<2|y&3)
	masks, r := g.table(c, tableMasks), g.rd()
	for _, item := range g.blockItems(c, bit) {
		if g.blockMask(c, item)&(1<<uint(kx<<4|kz<<2|ky)) == 0 {
			continue
		}
		for _, leaf := range g.brickLeaves(c, item, kx, ky, kz) {
			if r.u64(masks+uint64(leaf&0x3FF)*8)&voxel != 0 {
				return leaf, true
			}
		}
	}
	return 0, false
}

// LedgePath is the ledge finder's way from the feet to the landing its casts found. The landing's
// voxel goes to the ground (groundVoxel; false without one); when its walkable leaf has ledge faces, one voxel back from each
// (bit 26 z-1, 27 x-1, 28 z+1, 29 x+1), kept when that too has a ground with a walkable leaf; then one voxel up, whose floor
// point is the goal. The body's voxel is put on the floor as the timed move's is (MantlePath). The way is the search's
// (SearchVoxels, WayPoints), its first point the feet and its last a voxel lower.
func (g *Grid) LedgePath(feet, land [3]float32) ([][3]float32, bool) {
	v, ok := g.groundVoxel(VoxelOf(land))
	if !ok {
		return nil, false
	}
	if leaf, ok := g.walkableLeaf(v); ok && leaf&faceBits != 0 {
		back := v
		for bit, d := range [4][2]int{{0, -1}, {-1, 0}, {0, 1}, {1, 0}} {
			if leaf&(1<<uint(26+bit)) != 0 {
				back.X, back.Z = back.X+d[0], back.Z+d[1]
			}
		}
		if w, ok := g.groundVoxel(back); ok {
			if _, ok := g.walkableLeaf(w); ok {
				v = w
			}
		}
	}
	goal := Voxel{v.X, v.Y + 1, v.Z}
	way, ok := g.SearchVoxels(g.floorBody(feet), goal)
	if !ok {
		return nil, false
	}
	out := WayPoints(way)
	out[0] = feet
	out[len(out)-1][1] -= VoxelY
	return out, true
}

// floorBody is the body's voxel put on the floor: a voxel outside the free volume goes to the ground
// below the free volume and one voxel up; a voxel in it stays.
func (g *Grid) floorBody(at [3]float32) Voxel {
	body := VoxelOf(at)
	if !g.InVolume(body) {
		if ground, ok := g.groundVoxel(body); ok {
			body = Voxel{ground.X, ground.Y + 1, ground.Z}
		}
	}
	return body
}
