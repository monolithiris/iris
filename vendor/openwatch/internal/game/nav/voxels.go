// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

// The walkable set read voxel by voxel.
//
// A voxel's lookup is the client's (reads the free-volume set by the same steps; the walkable set's fields are the
// ones its node lookup reads): the cell of the voxel by its key, the block bit (x>>4)<<4 | (z>>4)<<2 | (y>>4) of the
// top mask, each layer of the block (an item of table 1) whose brick mask (table 7, item bits 8 to 17) has the brick bit
// ((x>>2)&3)<<4 | ((z>>2)&3)<<2 | ((y>>2)&3), the brick's leaves (brickLeaves), and the voxel bit (x&3)<<4 | (z&3)<<2 | (y&3)
// of a leaf's mask (table 7, the leaf's bits 0 to 9). A walkable voxel is the first voxel above the ground (docs,
// navigation-mesh section 2).
//
// A way over the walkable set is Path (path.go), the server's own search: the client plans no walk over the grid
// (navigation-mesh section 9.4; gap-training-bots).

// Voxel is a voxel's place in the whole grid: the cell's biased index times 64 plus the voxel in the cell, on each axis
// (the client's cursor coordinates, which step from cell to cell).
type Voxel struct{ X, Y, Z int }

const (
	cellBias  = 0x800 // the x and z cell indexes' bias in a key
	cellBiasY = 0x80  // the y cell index's bias
)

// VoxelOf is the voxel a position is in: the cell index is the truncated quotient, one less for a
// negative coordinate, and the voxel in the cell the truncated quotient of the rest, within 0..63.
func VoxelOf(p [3]float32) Voxel {
	axis := func(v, cell, voxel float32, bias int) int {
		index := int(v / cell)
		if v < 0 {
			index--
		}
		in := int((v - float32(index)*cell) / voxel)
		in = min(max(in, 0), 63)
		return (index+bias)*64 + in
	}
	return Voxel{axis(p[0], CellXZ, VoxelXZ, cellBias), axis(p[1], CellY, VoxelY, cellBiasY), axis(p[2], CellXZ, VoxelXZ, cellBias)}
}

// Point is a voxel's point: its middle along x and z, its floor plus 0.004 along y.
func (v Voxel) Point() [3]float32 {
	axis := func(c, bias int, cell, voxel, lift float32) float32 {
		return float32(c>>6-bias)*cell + float32(c&63)*voxel + lift
	}
	return [3]float32{axis(v.X, cellBias, CellXZ, VoxelXZ, VoxelXZ/2), axis(v.Y, cellBiasY, CellY, VoxelY, 0.004),
		axis(v.Z, cellBias, CellXZ, VoxelXZ, VoxelXZ/2)}
}

func (v Voxel) key() uint32 {
	return uint32(v.Y>>6)<<24 | uint32(v.Z>>6)<<12 | uint32(v.X>>6)
}

// Walkable reports whether the voxel is in the walkable set: the bit of its voxel in the brick's word of its block (bits.go), which holds what
// the tree says (TestWalkableMatchesTheTree).
func (g *Grid) Walkable(v Voxel) bool {
	c := g.cellOf(v.key())
	if c == nil {
		return false
	}
	x, y, z := v.X&63, v.Y&63, v.Z&63
	bit := (x>>4)<<4 | (z>>4)<<2 | y>>4
	if c.top&(1<<uint(bit)) == 0 {
		return false
	}
	return g.blockBits(c, bit)[((x>>2)&3)<<4|((z>>2)&3)<<2|(y>>2)&3]>>uint((x&3)<<4|(z&3)<<2|y&3)&1 != 0
}

// Locate is the walkable voxel a position stands in: its own, else the first of the three above it (a body's feet are in the
// voxel of its ground, the walkable one is the next up), else of the three below (takes the free volume's answer for
// which way to look, which is not read here); false
// for none.
func (g *Grid) Locate(p [3]float32) (Voxel, bool) {
	v := VoxelOf(p)
	for _, dy := range []int{0, 1, 2, 3, -1, -2, -3} {
		if w := (Voxel{v.X, v.Y + dy, v.Z}); g.Walkable(w) {
			return w, true
		}
	}
	return v, false
}
