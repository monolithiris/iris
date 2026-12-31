// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"math"
	"math/bits"
	"sync"
	"sync/atomic"
)

// What the way search asks millions of times, kept where it costs a memory read. Nothing here changes an answer: a Walkable is what the tree
// says (TestWalkableMatchesTheTree), a kept edge what edge says, and a whole search finds the very way it did (TestSearchMatchesReference);
// the proofs are in proofs/nav. A way search off the tick used 32% of the server's CPU in a live match (2026-11-05), most of it reading the tree.

// flatCells finds a cell by its key in a list as wide as the keys' box. The keys of a map lie close together, so that is little; a map
// whose box is larger than flatMost keeps to the grid's byKey.
type flatCells struct {
	cells               []*Cell
	loX, loY, loZ       int
	sizeX, sizeY, sizeZ int
}

const flatMost = 1 << 20

func keyParts(key uint32) (x, y, z int) {
	return int(key & 0xFFF), int(key >> 24), int(key >> 12 & 0xFFF)
}

func newFlatCells(cells []*Cell) flatCells {
	if len(cells) == 0 {
		return flatCells{}
	}
	loX, loY, loZ := keyParts(cells[0].Key)
	hiX, hiY, hiZ := loX, loY, loZ
	for _, c := range cells[1:] {
		x, y, z := keyParts(c.Key)
		loX, hiX = min(loX, x), max(hiX, x)
		loY, hiY = min(loY, y), max(hiY, y)
		loZ, hiZ = min(loZ, z), max(hiZ, z)
	}
	f := flatCells{loX: loX, loY: loY, loZ: loZ, sizeX: hiX - loX + 1, sizeY: hiY - loY + 1, sizeZ: hiZ - loZ + 1}
	if f.sizeX*f.sizeY*f.sizeZ > flatMost {
		return flatCells{}
	}
	f.cells = make([]*Cell, f.sizeX*f.sizeY*f.sizeZ)
	for _, c := range cells {
		x, y, z := keyParts(c.Key)
		f.cells[((x-loX)*f.sizeY+y-loY)*f.sizeZ+z-loZ] = c
	}
	return f
}

// cellOf is the cell of a key.
func (g *Grid) cellOf(key uint32) *Cell {
	f := &g.flat
	if f.cells == nil {
		return g.byKey[key]
	}
	x, y, z := keyParts(key)
	x, y, z = x-f.loX, y-f.loY, z-f.loZ
	if uint(x) >= uint(f.sizeX) || uint(y) >= uint(f.sizeY) || uint(z) >= uint(f.sizeZ) {
		return nil
	}
	return f.cells[(x*f.sizeY+y)*f.sizeZ+z]
}

// blockWords are a block's 64 bricks (by the brick bit of Walkable), each one word of its 64 voxels (by the voxel bit).
type blockWords = [64]uint64

// blobBits are the voxels of a blob's blocks, read from the tree when first asked: cells that share a blob share them.
type blobBits struct {
	blocks [64]atomic.Pointer[blockWords]
}

// blockBits are the words of the block of the top mask's bit. Two searches may read a block at once: they read the same words.
func (g *Grid) blockBits(c *Cell, bit int) *blockWords {
	if b := c.bits.blocks[bit].Load(); b != nil {
		return b
	}
	b := new(blockWords)
	r := g.rd()
	masks := g.table(c, tableMasks)
	items := g.blockItems(c, bit)
	for brick := range b {
		kx, kz, ky := brick>>4&3, brick>>2&3, brick&3
		for _, item := range items {
			if g.blockMask(c, item)&(1<<uint(brick)) == 0 {
				continue
			}
			for _, leaf := range g.brickLeaves(c, item, kx, ky, kz) {
				b[brick] |= r.u64(masks + uint64(leaf&0x3FF)*8)
			}
		}
	}
	c.bits.blocks[bit].CompareAndSwap(nil, b)
	return c.bits.blocks[bit].Load()
}

// edgeSet is edge for one reach, kept by block of each cell (a cell's neighbours decide it, so a cell does not share it with its blob).
type edgeSet struct {
	reach  int
	blocks []atomic.Pointer[blockWords]
}

func (g *Grid) edgesOf(reach int) *edgeSet {
	if e, ok := g.edges.Load(reach); ok {
		return e.(*edgeSet)
	}
	e, _ := g.edges.LoadOrStore(reach, &edgeSet{reach: reach, blocks: make([]atomic.Pointer[blockWords], len(g.cells)*64)})
	return e.(*edgeSet)
}

// holds is edge for a walkable voxel.
func (e *edgeSet) holds(g *Grid, v Voxel) bool {
	c := g.cellOf(v.key())
	x, y, z := v.X&63, v.Y&63, v.Z&63
	bit := (x>>4)<<4 | (z>>4)<<2 | y>>4
	at := &e.blocks[c.index*64+bit]
	words := at.Load()
	if words == nil {
		words = new(blockWords)
		kx, ky, kz := int(c.Key&0xFFF)<<6, int(c.Key>>24)<<6, int(c.Key>>12&0xFFF)<<6
		for brick, voxels := range g.blockBits(c, bit) {
			for rest := voxels; rest != 0; rest &= rest - 1 {
				at := bits.TrailingZeros64(rest)
				w := Voxel{
					kx | (bit>>4)<<4 | (brick>>4&3)<<2 | at>>4&3,
					ky | (bit&3)<<4 | (brick&3)<<2 | at&3,
					kz | (bit>>2&3)<<4 | (brick>>2&3)<<2 | at>>2&3,
				}
				if g.edge(w, e.reach) {
					words[brick] |= 1 << uint(at)
				}
			}
		}
		at.CompareAndSwap(nil, words)
		words = at.Load()
	}
	return words[((x>>2)&3)<<4|((z>>2)&3)<<2|(y>>2)&3]>>uint((x&3)<<4|(z&3)<<2|y&3)&1 != 0
}

// landed is where a gap's scan ends: no columns for no landing.
type landed struct {
	v    Voxel
	cols int
}

// landingKey names a gap's scan: the voxel, the way, the most voxels it looks down and the last column it does not look at.
type landingKey struct {
	at          uint64
	drop, after int
}

// landing is the first walkable voxel across a gap along (dx, dz) from v: the first column past column after holding one, its highest within
// BridgeColumns and drop voxels down (one up at most), and the columns it crossed. It is the map's alone, and kept: the scan looks at up to
// 210 voxels at the stand-in drop, for every way out of every voxel at a gap, in every search.
func (g *Grid) landing(v Voxel, dx, dz, drop, after int) (Voxel, int, bool) {
	key := landingKey{voxelKey(v)<<4 | uint64(dx+1)<<2 | uint64(dz+1), drop, after}
	g.landingsMu.RLock()
	known, ok := g.landings[key]
	g.landingsMu.RUnlock()
	if ok {
		return known.v, known.cols, known.cols > 0
	}
	var out landed
scan:
	for i := after + 1; i <= BridgeColumns; i++ {
		for dy := 1; dy >= -drop; dy-- {
			if w := (Voxel{v.X + dx*i, v.Y + dy, v.Z + dz*i}); g.Walkable(w) {
				out = landed{w, i}
				break scan
			}
		}
	}
	g.landingsMu.Lock()
	if g.landings == nil {
		g.landings = map[landingKey]landed{}
	}
	g.landings[key] = out
	g.landingsMu.Unlock()
	return out.v, out.cols, out.cols > 0
}

// MapBridge keeps the answers of a Bridge that reads the map alone, for every search on this grid: a ray per gap per search was a fifth of a
// search. Only a bridge whose answer never changes may be kept: never one that reads what stands on the map only for a time.
func (g *Grid) MapBridge(ask Bridge) Bridge {
	return func(from, to [3]float32) bool {
		key := [6]float32{from[0], from[1], from[2], to[0], to[1], to[2]}
		g.bridgesMu.RLock()
		known, ok := g.bridges[key]
		g.bridgesMu.RUnlock()
		if ok {
			return known
		}
		answer := ask(from, to)
		g.bridgesMu.Lock()
		if g.bridges == nil {
			g.bridges = map[[6]float32]bool{}
		}
		g.bridges[key] = answer
		g.bridgesMu.Unlock()
		return answer
	}
}

// searchNode is a voxel a search has come to. Nodes refer to each other by their place in searchSpace.nodes.
type searchNode struct {
	v      Voxel
	g, f   float64
	parent int32
	index  int32 // in the open list; -1 for none
	closed bool
}

// openEntry is a node on the open list, with its f beside it, so that the heap reads no node.
type openEntry struct {
	f    float64
	node int32
}

// searchSpace is what one search works in, used again by the next: the nodes, the table that finds them by voxel, the open list. The heap's
// steps are container/heap's, to the swap: which of two equal nodes comes first is part of which way is found.
type searchSpace struct {
	nodes []searchNode
	keys  []uint64 // by slot: a voxel's key plus one; 0 for a free slot
	slots []int32
	shift uint
	open  []openEntry
}

const searchSlotsFirst = 1 << 12

var inf = math.Inf(1)

// searchSpaceMost is the slots a space may keep for the next search.
const searchSpaceMost = 1 << 21

var searchSpaces = sync.Pool{New: func() any {
	return &searchSpace{keys: make([]uint64, searchSlotsFirst), slots: make([]int32, searchSlotsFirst), shift: 64 - 12}
}}

func takeSearchSpace() *searchSpace { return searchSpaces.Get().(*searchSpace) }

func (s *searchSpace) give() {
	if len(s.keys) > searchSpaceMost {
		return
	}
	clear(s.keys)
	s.nodes, s.open = s.nodes[:0], s.open[:0]
	searchSpaces.Put(s)
}

// voxelKey packs a walkable voxel: its cell indexes are 12 bits along x and z and 8 along y, and 6 bits more are the voxel in the cell.
func voxelKey(v Voxel) uint64 { return uint64(v.X)<<32 | uint64(v.Y)<<18 | uint64(v.Z) }

func (s *searchSpace) slot(key uint64) int {
	mask := len(s.keys) - 1
	at := int((key * 0x9E3779B97F4A7C15) >> s.shift)
	for s.keys[at] != 0 && s.keys[at] != key+1 {
		at = (at + 1) & mask
	}
	return at
}

// node is the place of the voxel's node, made now if the search had not come to it.
func (s *searchSpace) node(v Voxel) int32 {
	key := voxelKey(v)
	at := s.slot(key)
	if s.keys[at] != 0 {
		return s.slots[at]
	}
	n := int32(len(s.nodes))
	s.nodes = append(s.nodes, searchNode{v: v, g: inf, parent: -1, index: -1})
	s.keys[at], s.slots[at] = key+1, n
	if len(s.nodes)*2 > len(s.keys) {
		s.grow()
	}
	return n
}

func (s *searchSpace) grow() {
	keys, slots := s.keys, s.slots
	s.keys, s.slots = make([]uint64, len(keys)*2), make([]int32, len(keys)*2)
	s.shift--
	for i, key := range keys {
		if key != 0 {
			at := s.slot(key - 1)
			s.keys[at], s.slots[at] = key, slots[i]
		}
	}
}

func (s *searchSpace) swap(i, j int) {
	s.open[i], s.open[j] = s.open[j], s.open[i]
	s.nodes[s.open[i].node].index, s.nodes[s.open[j].node].index = int32(i), int32(j)
}

func (s *searchSpace) up(j int) {
	for {
		i := (j - 1) / 2 // parent
		if i == j || s.open[j].f >= s.open[i].f {
			break
		}
		s.swap(i, j)
		j = i
	}
}

func (s *searchSpace) down(i0, n int) bool {
	i := i0
	for {
		j1 := 2*i + 1
		if j1 >= n || j1 < 0 {
			break
		}
		j := j1
		if j2 := j1 + 1; j2 < n && s.open[j2].f < s.open[j1].f {
			j = j2
		}
		if s.open[j].f >= s.open[i].f {
			break
		}
		s.swap(i, j)
		i = j
	}
	return i > i0
}

func (s *searchSpace) push(node int32) {
	s.nodes[node].index = int32(len(s.open))
	s.open = append(s.open, openEntry{s.nodes[node].f, node})
	s.up(len(s.open) - 1)
}

func (s *searchSpace) pop() int32 {
	n := len(s.open) - 1
	s.swap(0, n)
	s.down(0, n)
	node := s.open[n].node
	s.open = s.open[:n]
	s.nodes[node].index = -1
	return node
}

// fix puts the node at i back in its place after its f changed.
func (s *searchSpace) fix(i int32) {
	s.open[i].f = s.nodes[s.open[i].node].f
	if !s.down(int(i), len(s.open)) {
		s.up(int(i))
	}
}
