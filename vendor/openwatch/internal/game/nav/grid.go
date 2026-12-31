// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package nav is a map's navigation data (the client's "AI cells"): its voxels, the client's locate and floor walk on them
// (floor.go) and the client's ledge finder on the same data.
//
// The data is the map's chunk 0x12 (GUID 0x0DD0001200000000 | the map's index): a sparse voxel grid, not a polygon mesh.
// The world is cut into cells of 16 x 22.390625 x 16 m, each cell into 64 x 64 x 64 voxels of 0.25 x 0.349853515625 x
// 0.25 m. A cell blob holds two sets of voxels as three-level trees of 64-bit masks over 4 x 4 x 4 children (blocks of 16
// voxels, bricks of 4, voxels), with layers. The walkable set is the one the finder reads: its leaves also carry, in bits
// 26 to 29 of their word, the faces of a ledge (+z, +x, -z, -x), and a table of one byte per leaf names the voxel inside
// the brick the ledge's point is in. (The cell and tree layout is documented in docs, navigation-mesh;
// the leaf's face bits and the point table are read from the client's finder, and.) The server
// keeps it packed (pack.go) in the data pack beside the map's collision (collision.Library.Navigation), after
// commit c6a7e5c6.
package nav

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/bits"
	"sync"

	"openwatch/internal/game/stu/stuname"
)

// The sizes the client builds the grid with (CODE: passes 16.0 and 22.4, 0x41800000 and 0x41B33333, to the
// constructor; a voxel is the cell's size over 64 rounded toward zero to 2^-12).
const (
	// VoxelXZ and VoxelY are a voxel's size along x/z and along y.
	VoxelXZ float32 = 0.25
	VoxelY  float32 = 1433.0 / 4096.0
	// CellXZ and CellY are a cell's size.
	CellXZ = 64 * VoxelXZ
	CellY  = 64 * VoxelY
)

const (
	studMagic     = 0x53545544
	cellsInstance = stuname.STUAIPathDataHash
	tables        = 17
)

// ErrFormat is a chunk that is not the navigation data this package reads.
var ErrFormat = errors.New("nav: bad navigation chunk")

// The cell's tables, by the index of their offset in the blob's header.
const (
	tableBlocks   = 1 // u64 block items of the walkable set, by the rank of the block's bit in the top mask
	tableBlockPos = 2 // 16-byte records: bytes 8 to 10 are a block's representative voxel
	tableNodes    = 3 // u16 lists: the octants of a block that have bricks, then one u16 per octant
	tableBricks   = 4 // {u16 first, u8 mask of the octant's bricks, u8}
	tableLeaves   = 5 // u32 leaves: a list {u16 first, u15 count} or the only leaf
	tableMasks    = 7 // u64 masks: a block's bricks, a leaf's voxels
	tablePoints   = 8 // one byte per leaf: the voxel inside the brick the leaf's point is in, 2 bits an axis
)

// Cell is one cell of the grid: its blob (used in place) and where it is.
type Cell struct {
	Key      uint32
	Min, Max [3]float32 // the cell's box
	base     int
	size     int
	off      [tables]uint64
	top      uint64 // the walkable set's top mask (blob +0x88)
	free     uint64 // the free volume's top mask (blob +0x90)
	blob     int    // the blob's index: cells of the same voxels share one
	index    int    // the cell's place in the grid's list
	bits     *blobBits
}

// Grid is a map's navigation.
type Grid struct {
	data  []byte
	blobs [][2]int // the cells' blobs in data: offset and length
	cells []*Cell
	byKey map[uint32]*Cell
	near  Ends     // where a partial way ended, for a search whose rules name no Ends
	far   sync.Map // nearestFar's answers: a position's voxel -> the walkable voxel it found (Voxel), or false for none
	flat  flatCells
	edges sync.Map // the edges kept for each reach (int -> *edgeSet)

	landingsMu sync.RWMutex
	landings   map[landingKey]landed // landing's answers, by voxel, way and drop

	bridgesMu sync.RWMutex
	bridges   map[[6]float32]bool // what a Bridge of the map alone answered (MapBridge)

	islandsOnce sync.Once
	islands     *islandSet // the walkable set's islands, found when first asked (islands.go)

	cutMu sync.Mutex
	// cuts are the islands under the last lists of boxes asked (IslandsAround), the newest last: a few, since a map's lists can cycle
	// (Oasis: two 36 m boxes whose idle loop takes their floor a voxel up and down every 3 s cut the whole map again at each
	// change, 130-230 ms a time) and two matches on one map share the grid
	cuts      []keptCut
	cutLabel  int32                   // the labels deriveCut gave (newCutLabel)
	boxes     map[[2]Voxel][]boxVoxel // the walkable voxels of the boxes cut lately (boxVoxels)
	boxesHeld int                     // the voxels in boxes
	// cutMarks are cutTaken's marks, one per walkable voxel, every one 0 between cuts (made at the first cut, kept with the grid).
	cutMarks []int32

	crc      uint64    // the path data's CRC (STUAIPathData m_collisionCRC, root +0x28): the key of the supplemental visibility
	tactical *tactical // the tactical volume map (tactical.go); nil for a map with none
}

// Parse reads the chunk of a map (GUID 0x0DD0001200000000 | index): the cells of its first structured block (the chunk's first
// qword), the path data's CRC, and the tactical volume map of its second block when the second qword names one (tactical.go).
func Parse(chunk []byte) (*Grid, error) {
	r := reader(chunk)
	block := r.u64(0)
	if !r.fits(block, 8) || r.u32(block) != studMagic {
		return nil, fmt.Errorf("%w: no structured block", ErrFormat)
	}
	count := r.u32(block + 4)
	var cellsAt uint64
	found := false
	for i := uint32(0); i < count && i < 64; i++ {
		at := block + uint64(r.u32(block+8+8*uint64(i)))
		if r.u32(at) == cellsInstance {
			cellsAt, found = at, true
		}
	}
	if !found {
		return nil, fmt.Errorf("%w: no cell instance", ErrFormat)
	}
	records, rn, err := r.array(block, r.u64(cellsAt+8), 24)
	if err != nil {
		return nil, err
	}
	blobs, bn, err := r.array(block, r.u64(cellsAt+0x18), 16)
	if err != nil {
		return nil, err
	}
	sizes := make([][2]int, bn)
	for i := range sizes {
		bytes, n, err := r.array(block, r.u64(blobs+16*uint64(i)), 1)
		if err != nil {
			return nil, err
		}
		sizes[i] = [2]int{int(bytes), int(n)}
	}
	keys := make([][2]uint32, rn)
	for i := range keys {
		at := records + 24*uint64(i)
		keys[i] = [2]uint32{uint32(r.u64(at)), r.u32(at + 16)}
	}
	g, err := build(chunk, sizes, keys)
	if err != nil {
		return nil, err
	}
	g.crc = r.u64(cellsAt + 0x28)
	if second := r.u64(8); second != 0 && r.fits(second, 8) && r.u32(second) == studMagic {
		if g.tactical, err = readTactical(chunk[second:]); err != nil {
			return nil, err
		}
	}
	return g, nil
}

// build is the grid over data whose blobs (offset, length) the keys' cells (key, blob index) name.
func build(data []byte, blobs [][2]int, keys [][2]uint32) (*Grid, error) {
	r := reader(data)
	type blob struct {
		base, size int
		off        [tables]uint64
		top, free  uint64
	}
	list := make([]blob, len(blobs))
	for i, bl := range blobs {
		b := blob{base: bl[0], size: bl[1]}
		if b.size < 0xA0 || !r.fits(uint64(b.base), uint64(b.size)) {
			return nil, fmt.Errorf("%w: a cell is shorter than its header", ErrFormat)
		}
		bytes := uint64(b.base)
		for k := range b.off {
			b.off[k] = r.u64(bytes + 8*uint64(k))
			if b.off[k] > uint64(b.size) {
				return nil, fmt.Errorf("%w: a table is outside its cell", ErrFormat)
			}
		}
		b.top, b.free = r.u64(bytes+0x88), r.u64(bytes+0x90)
		list[i] = b
	}
	g := &Grid{data: data, byKey: make(map[uint32]*Cell, len(keys)), blobs: blobs}
	blobBitsOf := make([]blobBits, len(list))
	for _, kv := range keys {
		key, index := kv[0], kv[1]
		if int(index) >= len(list) {
			return nil, fmt.Errorf("%w: a cell record names a missing blob", ErrFormat)
		}
		b := list[index]
		c := &Cell{Key: key, base: b.base, size: b.size, off: b.off, top: b.top, free: b.free, blob: int(index), index: len(g.cells), bits: &blobBitsOf[index]}
		ox := float32(int32(key&0xFFF)-0x800) * CellXZ
		oy := float32(int32((key>>24)&0xFF)-0x80) * CellY
		oz := float32(int32((key>>12)&0xFFF)-0x800) * CellXZ
		c.Min = [3]float32{ox, oy, oz}
		c.Max = [3]float32{ox + CellXZ, oy + CellY, oz + CellXZ}
		g.cells = append(g.cells, c)
		g.byKey[key] = c
	}
	g.flat = newFlatCells(g.cells)
	return g, nil
}

// Cells are the grid's cells.
func (g *Grid) Cells() []*Cell { return g.cells }

// reader reads little-endian fields of the chunk without going past it (a read past the end is zero).
type reader []byte

func (r reader) fits(at, n uint64) bool { return at <= uint64(len(r)) && n <= uint64(len(r))-at }

func (r reader) u64(at uint64) uint64 {
	if !r.fits(at, 8) {
		return 0
	}
	return binary.LittleEndian.Uint64(r[at:])
}

func (r reader) u32(at uint64) uint32 {
	if !r.fits(at, 4) {
		return 0
	}
	return binary.LittleEndian.Uint32(r[at:])
}

func (r reader) u16(at uint64) uint16 {
	if !r.fits(at, 2) {
		return 0
	}
	return binary.LittleEndian.Uint16(r[at:])
}

func (r reader) u8(at uint64) uint8 {
	if !r.fits(at, 1) {
		return 0
	}
	return r[at]
}

// array is a structured field {count, data offset}, both from the block.
func (r reader) array(block, field, elem uint64) (data, count uint64, err error) {
	at := block + field
	if !r.fits(at, 16) {
		return 0, 0, fmt.Errorf("%w: an array field is outside the chunk", ErrFormat)
	}
	count = r.u64(at)
	data = block + r.u64(at+8)
	if count > 1<<24 || !r.fits(data, count*elem) {
		return 0, 0, fmt.Errorf("%w: an array is outside the chunk", ErrFormat)
	}
	return data, count, nil
}

func (g *Grid) rd() reader { return reader(g.data) }

// table is the byte offset of one of the cell's tables in the chunk.
func (g *Grid) table(c *Cell, index int) uint64 { return uint64(c.base) + c.off[index] }

func (g *Grid) inside(c *Cell, at, n uint64) bool {
	return at >= uint64(c.base) && at+n <= uint64(c.base+c.size)
}

// blockItems are the layers of the block of the top mask's bit: the items of table 1 its rank names (a list when the head is
// below 2^63, else the head is the only item).
func (g *Grid) blockItems(c *Cell, bit int) []uint64 {
	r := g.rd()
	rank := uint64(bits.OnesCount64(c.top & (1<<uint(bit) - 1)))
	t1 := g.table(c, tableBlocks)
	if !g.inside(c, t1+rank*8, 8) {
		return nil
	}
	head := r.u64(t1 + rank*8)
	if head >= 1<<63 {
		return []uint64{head}
	}
	first, count := head&0xFFFFFFFF, (head>>32)&0x7FFFFFFF
	var out []uint64
	for i := uint64(0); i < count; i++ {
		at := t1 + (first+i)*8
		if !g.inside(c, at, 8) {
			break
		}
		out = append(out, r.u64(at))
	}
	return out
}

// blockPoint is the representative voxel of a block's layer (bytes 8 to 10 of its record of table 2).
func (g *Grid) blockPoint(c *Cell, item uint64) (x, y, z uint8) {
	at := g.table(c, tableBlockPos) + ((item>>51)&0xFFF)*16
	r := g.rd()
	return r.u8(at + 8), r.u8(at + 9), r.u8(at + 10)
}

// blockMask is the mask of the bricks of a layer of a block (table 7).
func (g *Grid) blockMask(c *Cell, item uint64) uint64 {
	return g.rd().u64(g.table(c, tableMasks) + ((item>>8)&0x3FF)*8)
}

// brickLeaves are the leaves of the brick (bx, by, bz in 0..3) of a layer of a block, as the client's lookup finds them
// : the octant's bricks, then the leaf or the list of leaves.
func (g *Grid) brickLeaves(c *Cell, item uint64, bx, by, bz int) []uint32 {
	r := g.rd()
	node := g.table(c, tableNodes) + ((item>>29)&0xFFF)*2
	if !g.inside(c, node, 2) {
		return nil
	}
	octant := uint((bx>>1)&1) | uint((bz>>1)&1)<<1 | uint((by>>1)&1)<<2
	present := r.u8(node)
	if present&(1<<octant) == 0 {
		return nil
	}
	below := uint64(bits.OnesCount8(present & (1<<octant - 1)))
	at := node + (below+1)*2
	if !g.inside(c, at, 2) {
		return nil
	}
	record := g.table(c, tableBricks) + uint64(r.u16(at))*4
	if !g.inside(c, record, 4) {
		return nil
	}
	inOctant := uint((bx)&1) | uint((bz)&1)<<1 | uint((by)&1)<<2
	entry := uint64(r.u16(record)) + uint64(bits.OnesCount8(r.u8(record+2)&(1<<inOctant-1)))
	t5 := g.table(c, tableLeaves)
	if !g.inside(c, t5+entry*4, 4) {
		return nil
	}
	lead := r.u32(t5 + entry*4)
	if lead >= 0x80000000 {
		return []uint32{lead}
	}
	first, count := uint64(lead&0xFFFF), uint64((lead>>16)&0x7FFF)
	var out []uint32
	for i := uint64(0); i < count; i++ {
		leaf := t5 + (first+i)*4
		if !g.inside(c, leaf, 4) {
			break
		}
		out = append(out, r.u32(leaf))
	}
	return out
}

// leafPoint is the voxel inside its brick that a leaf's point is in: 2 bits for x (0..1), y (4..5) and z (2..3) of the leaf's
// byte of table 8.
func (g *Grid) leafPoint(c *Cell, leaf uint32) (x, y, z int) {
	b := g.rd().u8(g.table(c, tablePoints) + uint64(leaf&0x3FF))
	return int(b & 3), int(b>>4) & 3, int(b>>2) & 3
}
