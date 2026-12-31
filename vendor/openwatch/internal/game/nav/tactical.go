// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"

	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/schema"
)

// The map's tactical volumes: the second structured block of the navigation chunk (the chunk's second qword locates it; its
// root is STUAITacticalVolumeMap, hash 0x5AE64839), and their visibility, which a supplemental asset of its own holds
// (STUAISupplementalPathDataFile, asset type 0x0B5) joined to the map by the first block's CRC.
//
// STUAITacticalVolumeMap (DATA, field offsets of the PC descriptor): +0x08 m_dynamicTreeDef {+0x08 m_aNodes (bytes), +0x18
// m_nodeCount, +0x1C m_root, +0x20 m_proxyCount}, +0x28 m_volumes, +0x38 m_chokes, +0x48 m_mainIslandIDs, +0x58 m_metaData, +0x68
// m_numIslands. A tree node is 0x40 bytes: its box (min at +0x00, max at +0x10, coarse units), the leaf's volume at +0x20, the
// children at +0x2C and +0x30, the height at +0x34 (0 for a leaf). STUAITacticalVolume is 0x68 bytes: +0x00 m_bits (u32 words),
// +0x30 the centroid, +0x50 the island, +0x54 m_id (its index), +0x58 the origin and +0x5E the size, three i16 each, in coarse
// cells. A coarse cell is four voxels on each axis: 1 x 1.3994 x 1 m, sixteen to a cell.
//
// The client's lookup of a point's volume (PC, as calls it for
// STUConfigVarGetClosestMainIslandSurface; the 's does the same):
// - normalizes the point (TacticalCell): its voxel, moved by with 3 and 20 onto the top of
// the solid under or around it: from a
// free voxel down one at a time, at most 20, to the first solid one; from a solid voxel up one at a time to the first free one,
// keeping the voxel before it, at most four steps; when neither finds one the voxel stays. Its coarse cell is the voxel
// shifted right by two on each axis, less the cell biases (16 x 0x800 along x and z, 16 x 0x80 along y);
// - walks the tree from m_root with a stack: a node whose box holds the point (inclusive: neither the node's max
// less the point nor the point less its min is negative on an axis) pushes child +0x2C then +0x30, so +0x30 is
// taken first; a leaf (height 0) whose volume holds the cell (: the cell less the origin within the size, the bit z
// + sizeZ (x + sizeX y) of m_bits set) is the answer if none was found before. No leaf: no volume.
//
// STUConfigVarGetClosestMainIslandSurface goes on only when the volume's island is in m_mainIslandIDs
// : the authored main islands, one per map ([0] on map 0x79F, [5] on 0xAFE, [1] on 0x6FE).

// TacticalVolume is one tactical volume: its island and centroid as the data holds them.
type TacticalVolume struct {
	ID       int
	Island   int32
	Centroid [3]float32
}

// tactical is the map's tactical volume map, read from its block (data, offsets from the block's start).
type tactical struct {
	block   []byte
	nodes   uint64 // the tree's nodes in block
	count   int32  // m_nodeCount
	root    int32
	volumes uint64 // m_volumes' records in block
	n       int
	main    []int32
	islands int32
	visible [][]Seen // by volume: the volumes it sees, by index (m_visibilityTo), from the supplemental file; nil until joined
}

// Seen is a volume one sees and how much of it (m_index, m_visibilityFactor).
type Seen struct {
	Index  int32
	Factor float32
}

// tacticalRoot is the hash of STUAITacticalVolumeMap.
const tacticalRoot = 0x5AE64839

// readTactical reads the tactical block (block: the bytes from the block's start); nil for none, an error for one that does not
// hold together.
func readTactical(block []byte) (*tactical, error) {
	r := reader(block)
	if !r.fits(0, 8) || r.u32(0) != studMagic {
		return nil, fmt.Errorf("%w: the tactical block is not a structured block", ErrFormat)
	}
	var root uint64
	found := false
	for i := uint32(0); i < r.u32(4) && i < 64; i++ {
		if at := uint64(r.u32(8 + 8*uint64(i))); r.u32(at) == tacticalRoot {
			root, found = at, true
		}
	}
	if !found {
		return nil, fmt.Errorf("%w: no tactical volume map", ErrFormat)
	}
	t := &tactical{block: block, count: int32(r.u32(root + 0x18)), root: int32(r.u32(root + 0x1C)), islands: int32(r.u32(root + 0x68))}
	nodes, bytes, err := r.array(0, r.u64(root+0x08), 1)
	if err != nil {
		return nil, err
	}
	if t.count < 0 || uint64(t.count)*0x40 > bytes || t.root >= t.count {
		return nil, fmt.Errorf("%w: the tactical tree's %d nodes in %d bytes", ErrFormat, t.count, bytes)
	}
	t.nodes = nodes
	volumes, n, err := r.array(0, r.u64(root+0x28), 0x68)
	if err != nil {
		return nil, err
	}
	t.volumes, t.n = volumes, int(n)
	main, mn, err := r.array(0, r.u64(root+0x48), 4)
	if err != nil {
		return nil, err
	}
	for i := range mn {
		t.main = append(t.main, int32(r.u32(main+4*i)))
	}
	return t, nil
}

func (t *tactical) record(i int) uint64 { return t.volumes + uint64(i)*0x68 }

func (t *tactical) volume(i int) TacticalVolume {
	r, at := reader(t.block), t.record(i)
	f := func(o uint64) float32 { return math.Float32frombits(r.u32(at + o)) }
	return TacticalVolume{ID: i, Island: int32(r.u32(at + 0x50)), Centroid: [3]float32{f(0x30), f(0x34), f(0x38)}}
}

// holds is: the volume's bit of the cell.
func (t *tactical) holds(i int, cell [3]int16) bool {
	r, at := reader(t.block), t.record(i)
	var local, size [3]int
	for k := range 3 {
		local[k] = int(cell[k] - int16(r.u16(at+0x58+2*uint64(k))))
		size[k] = int(int16(r.u16(at + 0x5E + 2*uint64(k))))
		if local[k] < 0 || local[k] >= size[k] {
			return false
		}
	}
	bit := local[2] + size[2]*(local[0]+size[0]*local[1])
	words, n, err := r.array(0, r.u64(at), 4)
	if err != nil || uint64(bit>>5) >= n {
		return false
	}
	return r.u32(words+4*uint64(bit>>5))>>(bit&31)&1 != 0
}

// lookup is for one cell: the first leaf, in the client's order, whose volume holds it; -1 for none.
func (t *tactical) lookup(cell [3]int16) int {
	r := reader(t.block)
	p := [3]float32{float32(cell[0]), float32(cell[1]), float32(cell[2])}
	stack := []int32{t.root}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if node < 0 || node >= t.count {
			continue
		}
		at := t.nodes + uint64(node)*0x40
		inside := true
		for k := range 3 {
			low, high := math.Float32frombits(r.u32(at+4*uint64(k))), math.Float32frombits(r.u32(at+0x10+4*uint64(k)))
			if high-p[k] < 0 || p[k]-low < 0 {
				inside = false
			}
		}
		if !inside {
			continue
		}
		if r.u32(at+0x34) != 0 {
			stack = append(stack, int32(r.u32(at+0x2C)), int32(r.u32(at+0x30)))
			continue
		}
		if v := int(r.u32(at + 0x20)); v >= 0 && v < t.n && t.holds(v, cell) {
			return v
		}
	}
	return -1
}

// TacticalCell is the coarse cell looks a position up in: its voxel normalized onto the top of the solid there.
func (g *Grid) TacticalCell(p [3]float32) [3]int16 {
	v := g.solidTop(VoxelOf(p))
	return [3]int16{int16(v.X>>2 - cellBias*16), int16(v.Y>>2 - cellBiasY*16), int16(v.Z>>2 - cellBias*16)}
}

// solidTop is with 3 and 20 (the comment above); the voxel itself when neither way finds the top.
func (g *Grid) solidTop(v Voxel) Voxel {
	solid := func(w Voxel) bool { return !g.InVolume(w) }
	if !solid(v) {
		for w, i := v, 0; i < 20; i++ {
			w.Y--
			if solid(w) {
				return w
			}
		}
		return v
	}
	for w, steps := v, 0; ; {
		up := Voxel{w.X, w.Y + 1, w.Z}
		if !solid(up) {
			return w
		}
		if steps++; steps > 3 {
			return v
		}
		w = up
	}
}

// HasTactical reports whether the map has tactical volumes.
func (g *Grid) HasTactical() bool { return g.tactical != nil }

// HasVisibility reports whether the map's volumes have their visibility joined (JoinVisibility).
func (g *Grid) HasVisibility() bool { return g.tactical != nil && g.tactical.visible != nil }

// TacticalVolumeAt is the tactical volume of a position; false for none, or a map with no volumes.
func (g *Grid) TacticalVolumeAt(p [3]float32) (TacticalVolume, bool) {
	if g.tactical == nil {
		return TacticalVolume{}, false
	}
	i := g.tactical.lookup(g.TacticalCell(p))
	if i < 0 {
		return TacticalVolume{}, false
	}
	return g.tactical.volume(i), true
}

// TacticalVolume is the volume of an id (m_id, its index); false for none.
func (g *Grid) TacticalVolume(id int) (TacticalVolume, bool) {
	if g.tactical == nil || id < 0 || id >= g.tactical.n {
		return TacticalVolume{}, false
	}
	return g.tactical.volume(id), true
}

// MainIsland reports whether an island is one of the map's authored main islands (m_mainIslandIDs).
func (g *Grid) MainIsland(island int32) bool {
	return g.tactical != nil && slices.Contains(g.tactical.main, island)
}

// OnMainIsland reports whether a position's tactical volume is on a main island: the test STUConfigVarGetClosestMainIslandSurface
// makes before it looks further.
func (g *Grid) OnMainIsland(p [3]float32) bool {
	v, ok := g.TacticalVolumeAt(p)
	return ok && g.MainIsland(v.Island)
}

// Visibility is how much of volume to volume from sees (m_visibilityFactor of from's m_visibilityTo entry for to); listed is false
// when from lists no entry for to, or the map's visibility is not joined.
func (g *Grid) Visibility(from, to int) (factor float32, listed bool) {
	if g.tactical == nil || from < 0 || from >= len(g.tactical.visible) {
		return 0, false
	}
	list := g.tactical.visible[from]
	i, ok := slices.BinarySearchFunc(list, int32(to), func(s Seen, t int32) int { return int(s.Index - t) })
	if !ok {
		return 0, false
	}
	return list[i].Factor, true
}

// SupplementalType is the asset type of the supplemental path data (STUAISupplementalPathDataFile).
const SupplementalType = 0x0B5

// The supplemental file's classes and fields (hashes of the schema).
const (
	supplementalFile  = 0x3F096936 // STUAISupplementalPathDataFile
	fieldVolumes      = 0xD4677044 // m_volumes
	fieldSrcCRC       = 0xC0F5956D // m_srcPathDataCRC
	fieldVisibilityTo = 0x16B120CA // m_visibilityTo
	fieldIndex        = 0xAE2D8911 // m_index
	fieldFactor       = 0x254EE325 // m_visibilityFactor
)

// JoinVisibility reads a supplemental path data asset and takes its visibility when its m_srcPathDataCRC is the map's path data
// CRC (the first block's root +0x28) and it lists one entry per volume; it reports whether it did.
func (g *Grid) JoinVisibility(asset []byte) bool {
	if g.tactical == nil || g.crc == 0 {
		return false
	}
	reg, err := schema.Builtin()
	if err != nil {
		return false
	}
	doc, err := stu.Decode(asset, reg)
	if err != nil || len(doc.Instances) == 0 {
		return false
	}
	root := doc.Instances[0]
	if root.Hash != supplementalFile {
		return false
	}
	if crc, _ := root.Fields[fieldSrcCRC].(uint64); crc != g.crc {
		return false
	}
	list, _ := root.Fields[fieldVolumes].([]any)
	if len(list) != g.tactical.n {
		return false
	}
	visible := make([][]Seen, len(list))
	for i, v := range list {
		volume, _ := v.(*stu.Instance)
		if volume == nil {
			continue
		}
		seen, _ := volume.Fields[fieldVisibilityTo].([]any)
		for _, s := range seen {
			entry, _ := s.(*stu.Instance)
			if entry == nil {
				continue
			}
			index, _ := entry.Fields[fieldIndex].(int64)
			factor, _ := entry.Fields[fieldFactor].(float32)
			visible[i] = append(visible[i], Seen{Index: int32(index), Factor: factor})
		}
		slices.SortFunc(visible[i], func(a, b Seen) int { return int(a.Index - b.Index) })
	}
	g.tactical.visible = visible
	return true
}

// encodeVisibility and decodeVisibility keep the joined visibility in a packed grid: a u32 count of volumes (0: not joined),
// then each volume's u32 count and its {i32 index, f32 factor} entries.
func encodeVisibility(visible [][]Seen) []byte {
	out := binary.LittleEndian.AppendUint32(nil, uint32(len(visible)))
	for _, list := range visible {
		out = binary.LittleEndian.AppendUint32(out, uint32(len(list)))
		for _, s := range list {
			out = binary.LittleEndian.AppendUint32(out, uint32(s.Index))
			out = binary.LittleEndian.AppendUint32(out, math.Float32bits(s.Factor))
		}
	}
	return out
}

func decodeVisibility(r reader, at *uint64) ([][]Seen, bool) {
	next := func() (uint32, bool) {
		if !r.fits(*at, 4) {
			return 0, false
		}
		v := r.u32(*at)
		*at += 4
		return v, true
	}
	n, ok := next()
	if !ok || n > maxRecords {
		return nil, false
	}
	if n == 0 {
		return nil, true
	}
	visible := make([][]Seen, n)
	for i := range visible {
		m, ok := next()
		if !ok || m > maxRecords {
			return nil, false
		}
		for range m {
			index, ok1 := next()
			factor, ok2 := next()
			if !ok1 || !ok2 {
				return nil, false
			}
			visible[i] = append(visible[i], Seen{Index: int32(index), Factor: math.Float32frombits(factor)})
		}
	}
	return visible, true
}
