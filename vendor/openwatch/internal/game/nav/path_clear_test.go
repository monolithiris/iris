// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"encoding/binary"
	"testing"
)

// One authored-format brick with sixteen walkable voxels at the same height.
func flatPathGrid(t *testing.T) *Grid {
	var all [][3]int
	for x := range 4 {
		for z := range 4 {
			all = append(all, [3]int{x, 0, z})
		}
	}
	return brickGrid(t, all)
}

// brickGrid is one authored-format brick, four voxels a side, with these of its voxels walkable.
func brickGrid(t *testing.T, walkable [][3]int) *Grid {
	t.Helper()
	blob := make([]byte, 0x120)
	for k := 0; k < tables; k++ {
		binary.LittleEndian.PutUint64(blob[8*k:], uint64(len(blob)))
	}
	for table, at := range map[int]int{tableBlocks: 0xA0, tableBlockPos: 0xB0, tableNodes: 0xC0,
		tableBricks: 0xD0, tableLeaves: 0xE0, tableMasks: 0xF0, tablePoints: 0x100} {
		binary.LittleEndian.PutUint64(blob[8*table:], uint64(at))
	}
	binary.LittleEndian.PutUint64(blob[0x88:], 1)
	binary.LittleEndian.PutUint64(blob[0xA0:], 1<<63)
	binary.LittleEndian.PutUint16(blob[0xC0:], 1)
	blob[0xD2] = 1
	binary.LittleEndian.PutUint32(blob[0xE0:], 0x80000001)
	binary.LittleEndian.PutUint64(blob[0xF0:], 1)
	var voxels uint64
	for _, v := range walkable {
		voxels |= 1 << uint(v[0]*16+v[2]*4+v[1])
	}
	binary.LittleEndian.PutUint64(blob[0xF8:], voxels)
	g, err := build(blob, [][2]int{{0, len(blob)}}, [][2]uint32{{0x80800800, 0}})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func TestAPathAndItsSmoothingRespectLiveGeometry(t *testing.T) {
	g := flatPathGrid(t)
	from, to := [3]float32{0.125, 0.004, 0.125}, [3]float32{0.875, 0.004, 0.125}
	clear := func(a, b [3]float32) bool {
		if (a[0] < 0.5) == (b[0] < 0.5) {
			return true
		}
		z := a[2] + (b[2]-a[2])*(0.5-a[0])/(b[0]-a[0])
		return z >= 0.75 // the door's open end is at the far side of the brick
	}
	way, ok := g.TowardClear(from, to, 0, nil, clear, false)
	if !ok || len(way) == 0 || way[len(way)-1] != to {
		t.Fatalf("no route around the live wall: %v", way)
	}
	last := from
	for _, point := range way {
		if !clear(last, point) {
			t.Fatalf("path shortcut crossed live geometry: %v -> %v", last, point)
		}
		last = point
	}
}

func TestAnOpenedDoorIsNotPoisonedByAPartialPathCache(t *testing.T) {
	g := flatPathGrid(t)
	from, to := [3]float32{0.125, 0.004, 0.125}, [3]float32{0.875, 0.004, 0.125}
	open := false
	clear := func(a, b [3]float32) bool { return open || (a[0] < 0.5) == (b[0] < 0.5) }
	blocked, ok := g.TowardClear(from, to, 0, nil, clear, false)
	if ok && len(blocked) > 0 && blocked[len(blocked)-1] == to {
		t.Fatal("closed door was crossed")
	}
	open = true
	way, ok := g.TowardClear(from, to, 0, nil, clear, false)
	if !ok || len(way) == 0 || way[len(way)-1] != to {
		t.Fatalf("the old blocked route survived the door opening: %v", way)
	}
}

func TestPathKeepsItsFirstVoxelWhenTheActorCannotCutTheCorner(t *testing.T) {
	g := flatPathGrid(t)
	from, start, to := [3]float32{0.03, 0.004, 0.07}, [3]float32{0.125, 0.004, 0.125}, [3]float32{0.875, 0.004, 0.125}
	clear := func(a, b [3]float32) bool { return a != from || b == start }
	way, ok := g.TowardClear(from, to, 0, nil, clear, false)
	if !ok || len(way) < 2 || way[0] != start || way[len(way)-1] != to {
		t.Fatalf("path omitted the reachable first voxel: %v", way)
	}
}

func TestClearPathStartsAtANearbyReachableVoxel(t *testing.T) {
	g := flatPathGrid(t)
	from, blocked, to := [3]float32{0.03, 0.004, 0.07}, [3]float32{0.125, 0.004, 0.125}, [3]float32{0.875, 0.004, 0.125}
	clear := func(a, b [3]float32) bool { return a != from || b != blocked }
	way, ok := g.TowardClear(from, to, 0, nil, clear, false)
	if !ok || len(way) == 0 || way[len(way)-1] != to {
		t.Fatalf("a blocked nearest voxel hid the reachable path: %v", way)
	}
}

// A pure clear is not asked of a step to a closed voxel, and the way is the same: the search drops that step whatever it answers.
func TestAPureClearFindsTheSameWayWithFewerAsks(t *testing.T) {
	g := flatPathGrid(t)
	from, to := [3]float32{0.125, 0.004, 0.125}, [3]float32{0.875, 0.004, 0.875}
	asks := 0
	clear := func(a, b [3]float32) bool {
		asks++
		if (a[0] < 0.5) == (b[0] < 0.5) {
			return true
		}
		return a[2]+(b[2]-a[2])*(0.5-a[0])/(b[0]-a[0]) >= 0.75
	}
	want, ok := g.TowardClear(from, to, 0, nil, clear, false)
	all := asks
	asks = 0
	got, pure := g.TowardClear(from, to, 0, nil, clear, true)
	if !ok || !pure || len(got) != len(want) {
		t.Fatalf("ways %v %v, %v %v", want, ok, got, pure)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("pure way %v, not %v", got, want)
		}
	}
	if asks >= all {
		t.Fatalf("pure search asked %d steps, the full one %d", asks, all)
	}
}
