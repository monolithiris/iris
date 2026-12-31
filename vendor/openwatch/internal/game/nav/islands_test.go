// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
)

// Catches: the walkable set's islands (nav.Grid.IslandOf: the parts the floor walk's step joins, sized in leaves) wrong on the
// missions' maps: the main island is the one with the most nodes, a cut-off floor is a small island, a place over the floor is on
// none, and two places a walk joins share their island. Retribution's map (0x079F): the main island 18,717 nodes, an island of 3
// nodes a metre from main ground, one of 12 nodes 11.5 m up; Uprising's (0x06FE): the main island 12,039 nodes; Storm Rising's
// (0x0AFE): the main island 13,758 nodes (its streets are joined by drops and jumps, which a step does not take: the next three
// islands have 9,718, 6,661 and 4,887 nodes).
func TestTheMissionMapsIslands(t *testing.T) {
	library := searchLibrary(t)
	for _, m := range []struct {
		guid uint64
		main [3]float32
		most int
	}{
		{guidname.MapRialtoArchives, [3]float32{-39.875, -0.3458535, -85.375}, 18717},
		{guidname.MapKingsRowArchives, [3]float32{-95.125, -3.8443887, -80.125}, 12039},
		{guidname.MapHavanaStormRising, [3]float32{}, 13758},
	} {
		g := library.NavigationNow(m.guid)
		if g == nil {
			t.Fatalf("map %X: no navigation", m.guid)
		}
		largest := 0
		for _, n := range nav.IslandSizes(g) {
			largest = max(largest, n)
		}
		if largest != m.most {
			t.Errorf("map %X: the largest island has %d nodes, want %d", m.guid, largest, m.most)
		}
		if m.main == ([3]float32{}) {
			continue
		}
		island, ok := g.IslandOf(m.main)
		if !ok || !island.Main || island.Nodes != m.most {
			t.Errorf("map %X: the main floor's island %+v (%v), want the main island of %d nodes", m.guid, island, ok, m.most)
		}
		if _, ok := g.IslandOf([3]float32{m.main[0], m.main[1] + 10, m.main[2]}); ok {
			t.Errorf("map %X: a place 10 m over the floor is on an island", m.guid)
		}
		walk := g.WalkFloor(m.main, [3]float32{m.main[0] + 2, m.main[1], m.main[2] + 2})
		if there, ok := g.IslandOf(walk.Point); !ok || there.ID != island.ID {
			t.Errorf("map %X: the floor walk's end %v is on island %+v (%v), not the start's", m.guid, walk.Point, there, ok)
		}
	}
	g := library.NavigationNow(guidname.MapRialtoArchives)
	for _, s := range []struct {
		at    [3]float32
		nodes int
	}{{[3]float32{-96.125, 0.004, -75.875}, 3}, {[3]float32{-8.125, 11.549166, -48.125}, 12}} {
		if island, ok := g.IslandOf(s.at); !ok || island.Main || island.Nodes != s.nodes {
			t.Errorf("Retribution %v: island %+v (%v), want %d nodes, not the main", s.at, island, ok, s.nodes)
		}
	}
}

// Catches: the islands under a list of boxes found by a recount of the whole walkable set each time the list changed, about 100 ms
// of a tick on Retribution's map every time a door's box moved (91 to 96 % of each slow tick of a mission run, by profile). Now they
// are found from the grid's own islands round the boxes alone (Grid.IslandsAround): on Retribution's map, for door-sized boxes
// over the main floor, a box that takes the 3-node island whole, and lists of several, every walkable voxel is on the island a
// recount finds (the same parts and sizes; the ids of the parts a box cuts off are their own), and a door's box on the main floor
// floods under a hundredth of the walkable set.
func TestTheIslandsUnderBoxesAreTheRecountsFoundRoundTheBoxes(t *testing.T) {
	g := searchLibrary(t).NavigationNow(guidname.MapRialtoArchives)
	if g == nil {
		t.Fatal("no navigation")
	}
	main := [3]float32{-39.875, -0.3458535, -85.375}
	box := func(at [3]float32, half, height float32) nav.Box {
		return nav.Box{Low: [3]float32{at[0] - half, at[1] - 0.5, at[2] - half}, High: [3]float32{at[0] + half, at[1] + height, at[2] + half}}
	}
	var voxels []nav.Voxel
	nav.EachWalkableVoxel(g, func(v nav.Voxel) { voxels = append(voxels, v) })
	var floor [][3]float32 // walkable places spread over the map
	for i := 0; i < len(voxels); i += len(voxels) / 40 {
		floor = append(floor, voxels[i].Point())
	}
	lists := [][]nav.Box{
		{box(main, 1, 2.5)},
		{box(main, 3, 2.5)},
		{box([3]float32{-96.125, 0.004, -75.875}, 1.5, 2)},
		{box(main, 1, 2.5), box([3]float32{-8.125, 11.549166, -48.125}, 1, 2)},
	}
	for i, p := range floor {
		lists = append(lists, []nav.Box{box(p, float32(1+i%4), 2.5)})
	}
	lists = append(lists, []nav.Box{box(floor[3], 2, 2.5), box(floor[11], 1, 2.5), box(floor[27], 4, 2.5)})
	splits := 0 // the parts the boxes cut off an island
	for k, list := range lists {
		bad, pair := islandsDiffer(g.IslandsAround(list), nav.RecountedIslands(g, list), voxels)
		for id := range pair {
			if id < 0 {
				splits++
			}
		}
		if bad > 0 {
			t.Errorf("list %d %v: %d walkable voxels on another island than the recount's", k, list, bad)
		}
	}
	if splits == 0 {
		t.Error("no list cut a part off an island: the comparison proves nothing")
	}
	if !nav.CutMarksClear(g) {
		t.Error("a cut left voxel marks behind: the next cut would read them")
	}
	if n := nav.CutFlooded(g, []nav.Box{box(main, 1, 2.5)}); n == 0 || n > len(voxels)/100 {
		t.Errorf("a door's box on the main floor flooded %d voxels of %d", n, len(voxels))
	}
}

// Catches: a list of boxes cut again each time a map's lists take turns (Oasis: two bobbing boxes cycle three lists every 3 s, and
// each change cut the whole map again, 130-230 ms on the tick). Asserts: lists that take turns, as many as the grid keeps, are each
// cut once and read from the cut kept after; one more puts out the one asked least lately, which is cut again when asked again.
func TestListsOfBoxesThatTakeTurnsAreCutOnce(t *testing.T) {
	g := searchLibrary(t).NavigationNow(guidname.MapRialtoArchives)
	if g == nil {
		t.Fatal("no navigation")
	}
	var voxels []nav.Voxel
	nav.EachWalkableVoxel(g, func(v nav.Voxel) { voxels = append(voxels, v) })
	var lists [][]nav.Box // a box on the floor of spots spread over the map: each takes voxels of its own
	for i := range nav.KeptCuts + 1 {
		p := voxels[(i+1)*len(voxels)/(nav.KeptCuts+2)].Point()
		lists = append(lists, []nav.Box{{Low: [3]float32{p[0] - 1, p[1] - 0.5, p[2] - 1}, High: [3]float32{p[0] + 1, p[1] + 2, p[2] + 1}}})
	}
	first := map[int]any{}
	for i := range nav.KeptCuts {
		first[i] = nav.CutOf(g.IslandsAround(lists[i]))
	}
	for round := range 3 {
		for i := range nav.KeptCuts {
			if c := nav.CutOf(g.IslandsAround(lists[i])); c != first[i] {
				t.Fatalf("round %d: list %d was cut again", round, i)
			}
		}
	}
	g.IslandsAround(lists[nav.KeptCuts]) // one more puts out list 0, the one asked least lately
	if c := nav.CutOf(g.IslandsAround(lists[1])); c != first[1] {
		t.Error("list 1 was cut again: the last list put out another than the one asked least lately")
	}
	if c := nav.CutOf(g.IslandsAround(lists[0])); c == first[0] {
		t.Errorf("list 0 was kept past %d lists", nav.KeptCuts)
	}
}

// Catches: a door cut again at every step of its clip (Ilios: its box moves a voxel every tick or two while it opens, each step a
// list of its own, 60-90 ms a cut on the tick) though the walkable voxels it takes stay the same. Asserts: a list whose boxes take
// the walkable voxels another's take, in the same order, reads the other's cut; one that takes more is cut on its own; and the
// islands of each are those a recount of the whole set under it finds.
func TestListsThatTakeTheSameWalkableVoxelsShareACut(t *testing.T) {
	g := searchLibrary(t).NavigationNow(guidname.MapRialtoArchives)
	if g == nil {
		t.Fatal("no navigation")
	}
	main := [3]float32{-39.875, -0.3458535, -85.375}
	door := nav.Box{Low: [3]float32{main[0] - 1, main[1] - 0.5, main[2] - 1}, High: [3]float32{main[0] + 1, main[1] + 2, main[2] + 1}}
	raised := door // the door a hand higher: its foot still under the floor's voxels' top, its head in the air
	raised.High[1] += 0.3
	air := nav.Box{Low: [3]float32{main[0] - 1, main[1] + 40, main[2] - 1}, High: [3]float32{main[0] + 1, main[1] + 42, main[2] + 1}}
	if g.Holds(air) {
		t.Fatal("the box in the air takes a walkable voxel")
	}
	wider := door
	wider.Low[0] -= 2
	base := nav.CutOf(g.IslandsAround([]nav.Box{door}))
	for name, list := range map[string][]nav.Box{"raised": {raised}, "with a box in the air": {door, air}} {
		if nav.BoxesKey(list) == nav.BoxesKey([]nav.Box{door}) {
			t.Fatalf("%s: the list's key is the door's: the test asks nothing", name)
		}
		if c := nav.CutOf(g.IslandsAround(list)); c != base {
			t.Errorf("%s: cut again though it takes the door's voxels", name)
		}
	}
	if c := nav.CutOf(g.IslandsAround([]nav.Box{wider})); c == base {
		t.Error("a wider door, which takes more voxels, read the door's cut")
	}
	var voxels []nav.Voxel
	nav.EachWalkableVoxel(g, func(v nav.Voxel) { voxels = append(voxels, v) })
	for _, list := range [][]nav.Box{{raised}, {door, air}, {wider}} {
		got, want := g.IslandsAround(list), nav.RecountedIslands(g, list)
		for i := 0; i < len(voxels); i += len(voxels) / 2000 {
			a, okA := got.VoxelIsland(voxels[i])
			b, okB := want.VoxelIsland(voxels[i])
			if okA != okB || a.Nodes != b.Nodes || a.Main != b.Main {
				t.Fatalf("voxel %v: %+v %v, the recount %+v %v", voxels[i], a, okA, b, okB)
			}
		}
	}
}

// Catches: a cut that walks other neighbours than the step's (cutNeighbours reads each voxel's looks back from the island set
// instead of looking again): its parts, and which of them keeps the island's id, follow the order its searches meet voxels in.
// Asserts: on maps of every kind, each walkable voxel's cutNeighbours are its stepNeighbours with a number, in the same order.
func TestTheCutsNeighboursAreTheStepsNeighbours(t *testing.T) {
	lib := searchLibrary(t)
	for _, m := range []uint64{guidname.MapRialtoArchives, guidname.MapNepal, guidname.MapOasis} {
		g := lib.NavigationNow(m)
		if g == nil {
			t.Fatalf("%#x: no navigation", m)
		}
		if v, n, bad := nav.CutNeighboursDiffer(g); bad {
			t.Errorf("%#x: voxel %v's cut neighbours are not its step neighbours (%d compared)", m, v, n)
		} else if n == 0 {
			t.Errorf("%#x: no voxel compared", m)
		}
	}
}

// islandsDiffer is the walkable voxels on another island under cut than under full (the same parts and sizes, whatever their ids),
// and the ids of cut's islands paired with full's.
func islandsDiffer(cut, full *nav.Islands, voxels []nav.Voxel) (int, map[int32]int32) {
	pair, back := map[int32]int32{}, map[int32]int32{}
	bad := 0
	for _, v := range voxels {
		a, okA := cut.VoxelIsland(v)
		b, okB := full.VoxelIsland(v)
		if okA != okB {
			bad++
			continue
		}
		if !okA {
			continue
		}
		if was, ok := pair[a.ID]; ok && was != b.ID || a.Nodes != b.Nodes {
			bad++
		}
		if was, ok := back[b.ID]; ok && was != a.ID {
			bad++
		}
		pair[a.ID], back[b.ID] = b.ID, a.ID
	}
	return bad, pair
}

// Catches: each list a door's moving box makes cut whole again (Oasis's spawn doors: 280,000 voxels flooded, 20-30 ms on the
// tick, for a box a voxel off a kept one). Now a list is cut from the kept cut nearest it (Grid.deriveCut). Asserts: on Rialto
// Archives, boxes that slide a voxel at a time, grow, shrink, split an island and join it again, and a box that leaves, each list
// cut from the one before (the chain as long as the grid lets it grow) has every walkable voxel on the island a recount finds.
func TestCutsMadeFromCutsAreTheRecounts(t *testing.T) {
	g := searchLibrary(t).NavigationNow(guidname.MapRialtoArchives)
	if g == nil {
		t.Fatal("no navigation")
	}
	var voxels []nav.Voxel
	nav.EachWalkableVoxel(g, func(v nav.Voxel) { voxels = append(voxels, v) })
	box := func(at [3]float32, halfX, halfZ float32) nav.Box {
		return nav.Box{Low: [3]float32{at[0] - halfX, at[1] - 0.5, at[2] - halfZ}, High: [3]float32{at[0] + halfX, at[1] + 2.5, at[2] + halfZ}}
	}
	main := [3]float32{-39.875, -0.3458535, -85.375}
	other := voxels[len(voxels)/3].Point()
	var lists [][]nav.Box
	for i := range 12 { // a wall over the main floor, sliding a voxel a list and growing till it cuts the floor across
		at := [3]float32{main[0] + float32(i)*0.25, main[1], main[2]}
		lists = append(lists, []nav.Box{box(at, 0.5, 1+float32(i)), box(other, 1, 1)})
	}
	for i := range 12 { // shrinking back, so the parts it cut off join again
		at := [3]float32{main[0] + float32(11-i)*0.25, main[1], main[2]}
		lists = append(lists, []nav.Box{box(at, 0.5, 12-float32(i)), box(other, 1, 1)})
	}
	lists = append(lists, []nav.Box{box(main, 0.5, 1)}) // the other box leaves
	deepest, splits := 0, 0
	for k, list := range lists {
		bad, pair := islandsDiffer(g.IslandsAround(list), nav.RecountedIslands(g, list), voxels)
		if bad > 0 {
			t.Errorf("list %d %v: %d walkable voxels on another island than the recount's", k, list, bad)
		}
		for id := range pair {
			if id < 0 {
				splits++
			}
		}
		deepest = max(deepest, nav.CutDepth(g, list))
	}
	if deepest < 2 || splits == 0 {
		t.Errorf("the chain grew to %d and %d parts were cut off: the comparison proves nothing", deepest, splits)
	}
	if !nav.CutMarksClear(g) {
		t.Error("a cut left voxel marks behind: the next cut would read them")
	}
}
