// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"math"
	"math/bits"
)

// The free volume, the client's locate of a position on the walkable set, and its walk along the floor.
//
// The free volume is the cell's second set of voxels: the same three levels as the walkable set's lookup, with its
// own top mask (blob +0x90) and tables (10 the block items, 11 the octant lists, 12 the brick records, 13 the leaves, 15 the
// masks: the cell's pointers +0x50, +0x58, +0x60, +0x68, +0x78, eight bytes a table as the walkable set's +0x18 .. +0x38 are
// tables 3 .. 7), the item's brick mask at bits 8..19, its octant list at bits 36..50 and a leaf's voxel mask at bits 0..11. It is
// the air over the walkable voxels, not the walkable voxels themselves (MEASURED on the Practice Range's hint points,
// TestTheFreeVolumeIsTheAirOverTheRangesHintPoints).
//
// The locate: the position's voxel when it is walkable; else, when the voxel is in the free
// volume, the first walkable of the three below it, otherwise of the three above it (out of the ground).
//
// The floor walk: a 2D walk over
// the voxel columns from the start's located voxel towards the end, one neighbouring column a step (along x, z or both: the one
// whose next voxel border the line crosses first, within floorTie; near the end the end's column decides), at the same height,
// else one voxel up, else one down. The point follows the start's x and z by whole voxels and takes the voxel's floor.
// It ends in the end's column (the end at the walk's height) or where no neighbour is walkable (where the line from the point
// before leaves the last voxel's square shrunk by floorShort, brought onto the segment, at that height). CODE for the entry, the
// set-up's constants and the locate and voxel point read here; the step order of (about 1,000 instructions) is not read
// line by line here (HYPOTHESIS, gap-blink-navigation, the neighbour project's reading, checked by its constants and depth limit): MEASURED, the blink
// fallback on it puts the blinks of 's session DF49 at frames 6749, 6782, 12256 and 12283 where the client put them
// (that branch's replays of the session, not ported).

const (
	tableFreeBlocks = 10
	tableFreeNodes  = 11
	tableFreeBricks = 12
	tableFreeLeaves = 13
	tableFreeMasks  = 15

	floorTiny  float32 = 1.1754944e-36   // a squared length under this is zero
	floorAxis  float32 = 1.1920929e-07   // an axis the line hardly moves along has no border crossing
	floorShort float32 = 0.004           // a shorter horizontal length is no walk; the square's shrink
	floorTie   float32 = 0.001           // the slack of "which border comes first"
	floorMax   float32 = math.MaxFloat32 // no crossing
	floorSteps         = 0x400           // the walk's depth limit
)

// InVolume reports whether the voxel is in the free volume.
func (g *Grid) InVolume(v Voxel) bool {
	c := g.byKey[v.key()]
	if c == nil {
		return false
	}
	x, y, z := v.X&63, v.Y&63, v.Z&63
	bit := (x>>4)<<4 | (z>>4)<<2 | y>>4
	if c.free&(1<<uint(bit)) == 0 {
		return false
	}
	r := g.rd()
	rank := uint64(bits.OnesCount64(c.free & (1<<uint(bit) - 1)))
	t1 := g.table(c, tableFreeBlocks)
	if !g.inside(c, t1+rank*8, 8) {
		return false
	}
	head := r.u64(t1 + rank*8)
	items := []uint64{head}
	if head < 1<<63 {
		items = items[:0]
		first, count := head&0xFFFFFFFF, (head>>32)&0x7FFFFFFF
		for i := uint64(0); i < count; i++ {
			at := t1 + (first+i)*8
			if !g.inside(c, at, 8) {
				break
			}
			items = append(items, r.u64(at))
		}
	}
	kx, ky, kz := (x>>2)&3, (y>>2)&3, (z>>2)&3
	brick := uint64(1) << uint(kx<<4|kz<<2|ky)
	voxel := uint64(1) << uint((x&3)<<4|(z&3)<<2|y&3)
	masks := g.table(c, tableFreeMasks)
	for _, item := range items {
		at := masks + ((item>>8)&0xFFF)*8
		if !g.inside(c, at, 8) || r.u64(at)&brick == 0 {
			continue
		}
		node := g.table(c, tableFreeNodes) + ((item>>36)&0x7FFF)*2
		if !g.inside(c, node, 2) {
			continue
		}
		octant := uint((kx>>1)&1) | uint((kz>>1)&1)<<1 | uint((ky>>1)&1)<<2
		present := r.u8(node)
		if present&(1<<octant) == 0 {
			continue
		}
		at = node + (uint64(bits.OnesCount8(present&(1<<octant-1)))+1)*2
		if !g.inside(c, at, 2) {
			continue
		}
		record := g.table(c, tableFreeBricks) + uint64(r.u16(at))*4
		if !g.inside(c, record, 4) {
			continue
		}
		in := uint(kx&1) | uint(kz&1)<<1 | uint(ky&1)<<2
		entry := uint64(r.u16(record)) + uint64(bits.OnesCount8(r.u8(record+2)&(1<<in-1)))
		t4 := g.table(c, tableFreeLeaves)
		if !g.inside(c, t4+entry*4, 4) {
			continue
		}
		lead := r.u32(t4 + entry*4)
		leaves := []uint32{lead}
		if lead < 0x80000000 {
			leaves = leaves[:0]
			first, count := uint64(lead&0xFFFF), uint64((lead>>16)&0x7FFF)
			for i := uint64(0); i < count; i++ {
				if leaf := t4 + (first+i)*4; g.inside(c, leaf, 4) {
					leaves = append(leaves, r.u32(leaf))
				}
			}
		}
		for _, leaf := range leaves {
			if at := masks + uint64(leaf&0xFFF)*8; g.inside(c, at, 8) && r.u64(at)&voxel != 0 {
				return true
			}
		}
	}
	return false
}

// LocateFloor is the client's locate of a position on the walkable set: its voxel when walkable, else of the three
// below it when it is in the free volume, of the three above it when it is not.
func (g *Grid) LocateFloor(p [3]float32) (Voxel, bool) {
	v := VoxelOf(p)
	if g.Walkable(v) {
		return v, true
	}
	dy := 1
	if g.InVolume(v) {
		dy = -1
	}
	for range 3 {
		v.Y += dy
		if g.Walkable(v) {
			return v, true
		}
	}
	return Voxel{}, false
}

// floorPoint is a voxel's point as the walk takes it: (the voxel in the cell times its size + half a voxel, or
// floorShort along y) + the cell's corner, in that order.
func floorPoint(v Voxel) [3]float32 { return voxelPoint(v, floorShort) }

// voxelPoint is floorPoint lifted by lift along y instead of floorShort.
func voxelPoint(v Voxel, lift float32) [3]float32 {
	axis := func(c, bias int, cell, voxel, lift float32) float32 {
		origin := float32(float32(c>>6-bias) * cell)
		return float32(float32(float32(float32(c&63)*voxel)+lift) + origin)
	}
	return [3]float32{axis(v.X, cellBias, CellXZ, VoxelXZ, VoxelXZ*0.5), axis(v.Y, cellBiasY, CellY, VoxelY, lift),
		axis(v.Z, cellBias, CellXZ, VoxelXZ, VoxelXZ*0.5)}
}

// FloorWalk is where a floor walk ended (Point), how far along the segment horizontally (T, 1 at the end) and every point it
// stood on, in order (the last one twice when it was blocked).
type FloorWalk struct {
	Point  [3]float32
	T      float32
	Points [][3]float32
}

func recip32(x float32) float32 {
	r := float32(1 / x)
	return float32(float32(2-float32(x*r)) * r)
}

func rsqrt32(s float32) float32 {
	r := float32(1 / math.Sqrt(float64(s)))
	return float32(float32(3-float32(float32(r*r)*s)) * float32(r*0.5))
}

// floorStep is the neighbouring column (dx, dz) of the walk's voxel and the point moved by whole voxels: at the same height, else one
// voxel up, else one down.
func (g *Grid) floorStep(v Voxel, p [3]float32, dx, dz int) (Voxel, [3]float32, bool) {
	v.X += dx
	v.Z += dz
	if dx != 0 {
		p[0] = float32(p[0] + float32(float32(dx)*VoxelXZ))
	}
	if dz != 0 {
		p[2] = float32(p[2] + float32(float32(dz)*VoxelXZ))
	}
	if g.Walkable(v) {
		return v, p, true
	}
	if up := (Voxel{v.X, v.Y + 1, v.Z}); g.Walkable(up) {
		return up, [3]float32{p[0], float32(p[1] + VoxelY), p[2]}, true
	}
	if down := (Voxel{v.X, v.Y - 1, v.Z}); g.Walkable(down) {
		return down, [3]float32{p[0], float32(p[1] - VoxelY), p[2]}, true
	}
	return Voxel{}, p, false
}

// WalkFloor walks the floor from start towards end (the client's walk as the blink's fallback asks it: neither of the
// segment's flags +0x20, +0x21).
func (g *Grid) WalkFloor(start, end [3]float32) FloorWalk {
	out := FloorWalk{Point: end, T: 1}
	from, ok := g.LocateFloor(start)
	d := [3]float32{float32(end[0] - start[0]), float32(end[1] - start[1]), float32(end[2] - start[2])}
	var length float32
	if s := float32(float32(float32(d[2]*d[2])+float32(d[0]*d[0])) + 0); s > floorTiny {
		length = float32(s * rsqrt32(s))
	}
	if !ok {
		out.T = 0
		return out
	}
	if !(length > floorShort) {
		return out
	}
	to, located := g.LocateFloor(end)
	if !located {
		to = VoxelOf(end)
	}
	out.T = 0
	signX, signZ := -1, -1
	if d[0] > 0 {
		signX = 1
	}
	if d[2] > 0 {
		signZ = 1
	}
	p0 := floorPoint(from)
	a, b := VoxelOf(start), VoxelOf(end)
	leftX, leftZ := abs(b.X-a.X), abs(b.Z-a.Z)
	var deltaX, deltaZ float32
	nextX, nextZ := floorMax, floorMax
	half := float32(VoxelXZ * 0.5)
	if abs32(d[0]) > floorAxis {
		border := float32(half - float32(p0[0]-start[0]))
		if d[0] > 0 {
			border = float32(float32(p0[0]-start[0]) + half)
		}
		r := recip32(d[0])
		nextX = float32(float32(r*border) * float32(signX))
		deltaX = float32(float32(r*VoxelXZ) * float32(signX))
	}
	if abs32(d[2]) > floorAxis {
		border := float32(half - float32(p0[2]-start[2]))
		if d[2] > 0 {
			border = float32(float32(p0[2]-start[2]) + half)
		}
		r := recip32(d[2])
		nextZ = float32(float32(r*border) * float32(signZ))
		deltaZ = float32(float32(r*VoxelXZ) * float32(signZ))
	}
	cur := from
	point := [3]float32{start[0], p0[1], start[2]}
	prev := point
	blocked := false
	for range floorSteps {
		out.Points = append(out.Points, point)
		if blocked {
			g.finishBlocked(&out, start, end, d, length, point, prev)
			return out
		}
		if cur.X == to.X && cur.Z == to.Z {
			out.Point[1], out.T = point[1], 1
			return out
		}
		if leftX < 0 && leftZ < 0 {
			break
		}
		alongX := leftX > 0 && float32(nextZ+floorTie) > nextX
		alongZ := leftZ > 0 && float32(nextX+floorTie) > nextZ
		if alongX == alongZ && (leftX <= 1 || leftZ <= 1) {
			e := floorPoint(to)
			alongX = abs32(float32(e[0]-point[0])) >= half
			alongZ = abs32(float32(e[2]-point[2])) >= half
		}
		dx, dz := 0, 0
		if alongX {
			dx = signX
		}
		if alongZ {
			dz = signZ
		}
		next, at, ok := g.floorStep(cur, point, dx, dz)
		if !ok {
			blocked = true
			continue
		}
		cur, prev, point = next, point, at
		if dx != 0 {
			leftX--
			nextX = float32(deltaX + nextX)
		}
		if dz != 0 {
			leftZ--
			nextZ = float32(deltaZ + nextZ)
		}
	}
	return out
}

// finishBlocked ends a walk with no neighbour left: where the line from the point before through the last one leaves the square
// about the point before (a voxel less floorShort across), onto the segment.
func (g *Grid) finishBlocked(out *FloorWalk, start, end, d [3]float32, length float32, point, prev [3]float32) {
	step := [3]float32{float32(point[0] - prev[0]), float32(point[1] - prev[1]), float32(point[2] - prev[2])}
	if s := float32(float32(float32(step[1]*step[1])+float32(step[0]*step[0])) + float32(step[2]*step[2])); !(s >= floorTiny) {
		out.Point, out.T = start, 0
		return
	}
	h := float32(float32(VoxelXZ-floorShort) * 0.5)
	tx, tz := floorMax, floorMax
	if abs32(step[0]) > floorAxis {
		r := recip32(step[0])
		tx = max(float32(float32(float32(h+prev[0])-prev[0])*r), float32(float32(float32(prev[0]-h)-prev[0])*r))
	}
	if abs32(step[2]) > floorAxis {
		r := recip32(step[2])
		tz = max(float32(float32(float32(h+prev[2])-prev[2])*r), float32(float32(float32(prev[2]-h)-prev[2])*r))
	}
	t := min(tx, tz)
	at := [3]float32{float32(float32(t*step[0]) + prev[0]), float32(float32(t*step[1]) + prev[1]), float32(float32(t*step[2]) + prev[2])}
	finishWalk(out, start, end, d, length, at)
}

// finishWalk brings at onto the segment along its unit direction (clamped to its ends), at at's height, with T its horizontal
// distance from the start over the segment's horizontal length.
func finishWalk(out *FloorWalk, start, end, d [3]float32, length float32, at [3]float32) {
	s := float32(float32(float32(d[0]*d[0])+float32(d[1]*d[1])) + float32(d[2]*d[2]))
	var unit [3]float32
	full := float32(-1)
	if s >= floorTiny {
		k := rsqrt32(s)
		unit = [3]float32{float32(k * d[0]), float32(k * d[1]), float32(k * d[2])}
		full = float32(k * s)
		if !(full >= 0) {
			unit = [3]float32{}
		}
	}
	q := [3]float32{float32(float32(at[0]-start[0]) * unit[0]), float32(float32(at[1]-start[1]) * unit[1]), float32(float32(at[2]-start[2]) * unit[2])}
	proj := float32(float32(q[1]+q[0]) + q[2])
	var p [3]float32
	switch {
	case !(proj >= 0):
		p = start
	case proj > full:
		p = end
	default:
		p = [3]float32{float32(float32(proj*unit[0]) + start[0]), float32(float32(proj*unit[1]) + start[1]), float32(float32(proj*unit[2]) + start[2])}
	}
	p[1] = at[1]
	out.Point = p
	out.T = 0
	v := [3]float32{float32(p[0] - start[0]), 0, float32(p[2] - start[2])}
	if s2 := float32(float32(v[2]*v[2]) + float32(v[0]*v[0])); s2 >= floorTiny {
		if dist := float32(rsqrt32(s2) * s2); dist > 0 {
			out.T = max(min(float32(dist/length), 1), 0)
		}
	}
}

func abs32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
