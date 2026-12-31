// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav_test

import (
	"fmt"
	"hash/fnv"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
	"openwatch/internal/testutil"
)

// The maps the search is compared on: Hanamura, Route 66, Gibraltar, King's Row, Junkertown (the largest walkable set of the Vs AI maps).
var searchMaps = []struct {
	name string
	guid uint64
}{
	{"hanamura", guidname.MapHanamura}, {"route66", guidname.MapRoute66}, {"gibraltar", guidname.MapWatchpointGibraltar},
	{"kings", guidname.MapKingsRow}, {"junkertown", guidname.MapJunkertown},
}

func searchLibrary(t *testing.T) *collision.Library {
	t.Helper()
	dir := os.Getenv("OW_COLLISION_CACHE")
	if dir == "" {
		dir = filepath.Join(gamedatatest.RepoRoot(t), "local", "collision")
	}
	path := filepath.Join(t.TempDir(), "game_path.txt")
	if err := os.WriteFile(path, []byte(gamedatatest.Game(t)), 0o644); err != nil {
		t.Fatal(err)
	}
	library, err := collision.NewLibrary(testutil.DataDir(t), dir, path, nil, quiet{})
	if err != nil {
		t.Fatal(err)
	}
	return library
}

// A search against live geometry toward a goal it cannot reach stops at nav.ClearLimit voxels and walks as near as it got. MEASURED
// (2026-11-27, live match 49DB): a Practice Range training bot's search toward a goal across the map looked at every voxel it
// reached, 71102 of them with 1.45 M wall rays, and its tick took 687 ms. Here a cut at x = 30 stands for that geometry.
func TestAClearSearchTowardAnUnreachableGoalStopsAtItsLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the Practice Range's navigation")
	}
	g := searchLibrary(t).NavigationNow(guidname.MapPracticeRange)
	if g == nil {
		t.Fatal("no navigation for the Practice Range")
	}
	from, to := [3]float32{74.3421, -2, 6.1997}, [3]float32{16.125, 2.1031, 0.125}
	asks := 0
	clear := func(a, b [3]float32) bool {
		asks++
		return a[0] > 30 && b[0] > 30
	}
	way, ok := g.TowardClearWithin(from, to, 0.5, clear, clear, true, nav.ClearLimit)
	if !ok || len(way) == 0 || way[len(way)-1] == to {
		t.Fatalf("no way as near as the cut lets it get: %v %v", way, ok)
	}
	// eight steps out of each voxel it looks at, and the smoothing's asks along the way it found; with no limit it asked 373897 times
	if most := 1 << 16; asks > most {
		t.Fatalf("the search asked the geometry %d times, more than the %d its limit allows", asks, most)
	}
	t.Logf("%d asks, the way ends at %v", asks, way[len(way)-1])

	// in parts of 512 voxels (the training bots' budget a tick) the same way, after a part for each 512 of its limit
	search := g.StartClearSearch(from, to, 0.5, clear, true, nav.ClearLimit)
	parts := 0
	for done := false; !done; parts++ {
		var got [][3]float32
		var gotOK bool
		got, gotOK, done = search.Run(512, clear, clear, true)
		if done && (gotOK != ok || !reflect.DeepEqual(got, way)) {
			t.Fatalf("in parts: %v %v, not %v %v", got, gotOK, way, ok)
		}
	}
	if parts < nav.ClearLimit/512 {
		t.Fatalf("the search ended in %d parts of 512 voxels, fewer than its limit of %d needs", parts, nav.ClearLimit)
	}
}

// Catches: a search run in parts (nav.ClearSearch) that looks at its voxels in another order than the whole search, loses its random
// draws or its nearest voxel between parts, or ends early or late at its limit. The same questions as the whole search's, in parts of
// a few voxels each with pure taken in turns: the same ways bit for bit, toward goals reached and not, with gaps crossed and not.
func TestAClearSearchInPartsFindsTheWholeSearchsWays(t *testing.T) {
	library := searchLibrary(t)
	for _, m := range searchMaps {
		t.Run(m.name, func(t *testing.T) {
			g := library.NavigationNow(m.guid)
			if g == nil {
				t.Fatalf("no navigation for %s", m.name)
			}
			voxels := walkableVoxels(g, lcg(m.guid)+2, 30)
			clear := func(a, b [3]float32) bool { return endsHash(a, b)%5 != 0 }
			parted, reached := 0, 0
			for i := 0; i+1 < len(voxels); i++ {
				from, to := voxels[i].Point(), voxels[i+1].Point()
				if i%2 == 1 {
					from[0], from[2] = from[0]+0.6, from[2]-0.4
				}
				var bridge nav.Bridge
				if i%3 == 0 {
					bridge = pureBridge
				}
				limit := []int{nav.ClearLimit, 8192}[i%2]
				want, wantOK := g.TowardClearWithin(from, to, 0.5, bridge, clear, true, limit)
				search := g.StartClearSearch(from, to, 0.5, clear, true, limit)
				var got [][3]float32
				var ok, done bool
				parts := 0
				for !done {
					got, ok, done = search.Run(37, bridge, clear, parts%2 == 0)
					parts++
					if parts > limit {
						t.Fatalf("%v to %v: still running after %d parts", from, to, parts)
					}
				}
				if ok != wantOK || !reflect.DeepEqual(got, want) {
					t.Fatalf("%v to %v (limit %d, gaps %v): in parts %v %v, not %v %v", from, to, limit, bridge != nil, got, ok, want, wantOK)
				}
				if parts > 1 {
					parted++
				}
				if wantOK && len(want) > 0 && want[len(want)-1] == to {
					reached++
				}
			}
			if parted == 0 || reached == 0 {
				t.Fatalf("%d searches ran in more than one part, %d reached their goal", parted, reached)
			}
			t.Logf("%d searches agree, %d in more than one part, %d reached their goal", len(voxels)-1, parted, reached)
		})
	}
}

// endsHash mixes a step's ends, for a clear that answers by them alone.
func endsHash(a, b [3]float32) uint64 {
	h := uint64(14695981039346656037)
	for _, f := range [...]float32{a[0], a[1], a[2], b[0], b[1], b[2]} {
		h = (h ^ uint64(math.Float32bits(f))) * 1099511628211
	}
	return h ^ h>>29
}

// Catches: a pure search that leaves out an ask its way depends on (a step that lowers an open voxel's f, a gap's step, which draws a
// random number, the start's voxels asked out of their order). The same questions with pure off (every step asked, the search as it
// was) and on, against a clear that answers by its ends alone, shuts about one step in five and two in three of the start's: the same
// starts and ways bit for bit, starts off their voxel too, with gaps crossed and not, and the pure one asks fewer.
func TestAPureClearSearchFindsTheSameWaysOnTheMaps(t *testing.T) {
	library := searchLibrary(t)
	for _, m := range searchMaps {
		t.Run(m.name, func(t *testing.T) {
			g := library.NavigationNow(m.guid)
			if g == nil {
				t.Fatalf("no navigation for %s", m.name)
			}
			voxels := walkableVoxels(g, lcg(m.guid)+1, 40)
			var from [3]float32
			asks := 0
			clear := func(a, b [3]float32) bool {
				asks++
				if a == from {
					return endsHash(a, b)%3 == 0
				}
				return endsHash(a, b)%5 != 0
			}
			full, pure, scanned := 0, 0, 0
			for i := 0; i+1 < len(voxels); i++ {
				from = voxels[i].Point()
				if i%2 == 1 { // off its voxel, as a bot at a wall's foot
					from[0], from[2] = from[0]+0.6, from[2]-0.4
				}
				want, wantOK := g.NearestClear(from, clear, false)
				got, gotOK := g.NearestClear(from, clear, true)
				if got != want || gotOK != wantOK {
					t.Fatalf("start round %v: pure %v %v, not %v %v", from, got, gotOK, want, wantOK)
				}
				if located, ok := g.Locate(from); !ok || located != want {
					scanned++
				}
				var bridge nav.Bridge
				if i%3 == 0 {
					bridge = pureBridge
				}
				to, limit := voxels[i+1].Point(), []int{nav.ClearLimit, 8192}[i%2]
				asks = 0
				wantWay, wantOK := g.TowardClearWithin(from, to, 0.5, bridge, clear, false, limit)
				full += asks
				asks = 0
				gotWay, gotOK := g.TowardClearWithin(from, to, 0.5, bridge, clear, true, limit)
				pure += asks
				if gotOK != wantOK || !reflect.DeepEqual(gotWay, wantWay) {
					t.Fatalf("%v to %v (limit %d, gaps %v): pure %v %v, not %v %v", from, to, limit, bridge != nil, gotWay, gotOK, wantWay, wantOK)
				}
			}
			if pure >= full || scanned == 0 {
				t.Fatalf("pure asked %d times, the full search %d; %d starts looked round", pure, full, scanned)
			}
			t.Logf("%d searches agree: %d asks pure, %d full; %d starts looked round their voxel", len(voxels)-1, pure, full, scanned)
		})
	}
}

// walkableVoxels samples up to most walkable voxels of the grid, spread over its cells by the seed.
func walkableVoxels(g *nav.Grid, seed lcg, most int) []nav.Voxel {
	var out []nav.Voxel
	cells := g.Cells()
	for tries := 0; len(out) < most && tries < most*4000; tries++ {
		c := cells[int(seed.next())%len(cells)]
		v := nav.VoxelOf([3]float32{c.Min[0] + seed.unit()*nav.CellXZ, c.Min[1] + seed.unit()*nav.CellY, c.Min[2] + seed.unit()*nav.CellXZ})
		if g.Walkable(v) {
			out = append(out, v)
		}
	}
	return out
}

// pureBridge answers by its ends alone, as the map's collision does: about one gap in three is crossed.
func pureBridge(a, b [3]float32) bool {
	h := fnv.New32a()
	fmt.Fprint(h, a, b)
	return h.Sum32()%3 == 0
}

// Catches: a lookup that answers otherwise than the tree (the voxels' bits, a cell shared by another's blob). Every voxel of every block a
// cell's top mask names on two maps, and outside the cells.
func TestWalkableMatchesTheTree(t *testing.T) {
	library := searchLibrary(t)
	for _, m := range searchMaps[:2] {
		g := library.NavigationNow(m.guid)
		if g == nil {
			t.Fatalf("no navigation for %s", m.name)
		}
		seen, walkable := map[int]bool{}, 0
		for _, c := range g.Cells() {
			if seen[nav.CellBlob(c)] {
				continue
			}
			seen[nav.CellBlob(c)] = true
			b := nav.VoxelOf([3]float32{c.Min[0] + 0.1, c.Min[1] + 0.1, c.Min[2] + 0.1})
			base := nav.Voxel{X: b.X &^ 63, Y: b.Y &^ 63, Z: b.Z &^ 63}
			for x := range 64 {
				for y := range 64 {
					for z := range 64 {
						v := nav.Voxel{X: base.X + x, Y: base.Y + y, Z: base.Z + z}
						got := g.Walkable(v)
						if got != g.RefWalkable(v) {
							t.Fatalf("%s: voxel %v: %v, the tree says otherwise", m.name, v, got)
						}
						if got {
							walkable++
						}
					}
				}
			}
		}
		for _, v := range []nav.Voxel{{}, {X: 1 << 18, Y: 1 << 14, Z: 1 << 18}, {X: -5, Y: -5, Z: -5}, {X: 1 << 40, Y: 3, Z: 9}} {
			if g.Walkable(v) != g.RefWalkable(v) {
				t.Errorf("%s: voxel %v off the grid differs", m.name, v)
			}
		}
		if walkable == 0 {
			t.Fatalf("%s: no walkable voxel read", m.name)
		}
		t.Logf("%s: %d blobs agree, %d walkable voxels", m.name, len(seen), walkable)
	}
}

// Catches: a search that is faster and finds another way. The same questions to the search and to the reference (the search as it was,
// reference_test.go): whole ways compared bit for bit, with and without gaps crossed, with a clearance, boxes in the way, and ways that fall
// short.
func TestSearchMatchesReference(t *testing.T) {
	library := searchLibrary(t)
	for _, m := range searchMaps {
		t.Run(m.name, func(t *testing.T) {
			t.Parallel() // the reference takes 12 to 23 s a map
			g := library.NavigationNow(m.guid)
			if g == nil {
				t.Fatalf("no navigation for %s", m.name)
			}
			seed := lcg(m.guid)
			voxels := walkableVoxels(g, seed, 60)
			if len(voxels) < 20 {
				t.Fatalf("only %d walkable voxels sampled", len(voxels))
			}
			found, short, none := 0, 0, 0
			for i := 0; i+1 < len(voxels); i++ {
				a, b := voxels[i], voxels[i+1]
				clearance := []float32{0.5, 0, 1.5}[i%3]
				var bridge nav.Bridge
				if i%2 == 0 {
					bridge = pureBridge
				}
				var list []nav.Box
				if i%5 == 0 { // a box half way along
					p, q := a.Point(), b.Point()
					mid := [3]float32{(p[0] + q[0]) / 2, (p[1] + q[1]) / 2, (p[2] + q[2]) / 2}
					list = []nav.Box{{Low: [3]float32{mid[0] - 3, mid[1] - 3, mid[2] - 3}, High: [3]float32{mid[0] + 3, mid[1] + 3, mid[2] + 3}}}
				}
				to := b.Point()
				partial := i%4 != 3
				want, wantOK := g.RefSearch(a, b, to, clearance, partial, bridge, list)
				got, gotOK := g.Search(a, b, to, clearance, partial, bridge, list)
				if gotOK != wantOK || !reflect.DeepEqual(got, want) {
					t.Fatalf("%v to %v (clearance %v, bridge %v, boxes %d, partial %v): got %v %v, want %v %v", a, b, clearance, bridge != nil, len(list), partial, gotOK, got, wantOK, want)
				}
				switch {
				case !wantOK:
					none++
				case want[len(want)-1] == to:
					found++
				default:
					short++
				}
			}
			t.Logf("%d ways agree: %d reached, %d fell short, %d none", len(voxels)-1, found, short, none)
			if found == 0 {
				t.Error("no way reached its goal: the comparison shows nothing")
			}
		})
	}
}

// Catches: an edge kept for the map that differs from the one worked out (a block's bits, a reach kept under another).
func TestEdgeSetMatchesEdge(t *testing.T) {
	library := searchLibrary(t)
	g := library.NavigationNow(searchMaps[0].guid)
	if g == nil {
		t.Fatal("no navigation")
	}
	for _, v := range walkableVoxels(g, 7, 3000) {
		for _, reach := range []int{1, 2, 6} {
			if got, want := g.EdgeKept(v, reach), g.RefEdge(v, reach); got != want {
				t.Fatalf("voxel %v reach %d: %v, want %v", v, reach, got, want)
			}
		}
	}
}

// Catches: a kept bridge that answers for another pair of ends, or asks again.
func TestMapBridgeKeepsTheAnswers(t *testing.T) {
	library := searchLibrary(t)
	g := library.NavigationNow(searchMaps[0].guid)
	if g == nil {
		t.Fatal("no navigation")
	}
	asked := 0
	kept := g.MapBridge(func(a, b [3]float32) bool { asked++; return pureBridge(a, b) })
	voxels := walkableVoxels(g, 11, 40)
	for round := range 2 {
		for i := 0; i+1 < len(voxels); i++ {
			a, b := voxels[i].Point(), voxels[i+1].Point()
			if kept(a, b) != pureBridge(a, b) {
				t.Fatalf("round %d: %v to %v answered otherwise", round, a, b)
			}
		}
	}
	if asked != len(voxels)-1 {
		t.Errorf("asked %d times for %d pairs", asked, len(voxels)-1)
	}
}

// Catches: what searches share going wrong when they run together, as the bots' do beside the tick (run it with -race): each of several searches at
// once answers as it does alone.
func TestSearchesAtOnce(t *testing.T) {
	library := searchLibrary(t)
	g := library.NavigationNow(searchMaps[0].guid)
	if g == nil {
		t.Fatal("no navigation")
	}
	voxels := walkableVoxels(g, 23, 13)
	bridge := g.MapBridge(pureBridge)
	type answer struct {
		way [][3]float32
		ok  bool
	}
	alone := make([]answer, len(voxels)-1)
	for i := range alone {
		alone[i].way, alone[i].ok = g.RefSearch(voxels[i], voxels[i+1], voxels[i+1].Point(), 0.5, true, pureBridge, nil)
	}
	var group sync.WaitGroup
	for range 6 {
		group.Add(1)
		go func() {
			defer group.Done()
			for i := range alone {
				way, ok := g.Search(voxels[i], voxels[i+1], voxels[i+1].Point(), 0.5, true, bridge, nil)
				if ok != alone[i].ok || !reflect.DeepEqual(way, alone[i].way) {
					t.Errorf("search %d differs when run with others", i)
				}
			}
		}()
	}
	group.Wait()
}

// TestSearchSpeed reports the search's time against the reference's over the same questions. Timings only: it fails on nothing but no gain.
func TestSearchSpeed(t *testing.T) {
	if os.Getenv("OW_NAV_SPEED") == "" {
		t.Skip("set OW_NAV_SPEED=1")
	}
	library := searchLibrary(t)
	for _, m := range searchMaps {
		g := library.NavigationNow(m.guid)
		if g == nil {
			t.Fatalf("no navigation for %s", m.name)
		}
		voxels := walkableVoxels(g, lcg(m.guid), 40)
		run := func(f func(a, b nav.Voxel, to [3]float32) ([][3]float32, bool)) (time.Duration, time.Duration) {
			var worst time.Duration
			begin := time.Now()
			for i := 0; i+1 < len(voxels); i++ {
				one := time.Now()
				f(voxels[i], voxels[i+1], voxels[i+1].Point())
				worst = max(worst, time.Since(one))
			}
			return time.Since(begin), worst
		}
		before, worstBefore := run(func(a, b nav.Voxel, to [3]float32) ([][3]float32, bool) {
			return g.RefSearch(a, b, to, 0.5, true, pureBridge, nil)
		})
		first, _ := run(func(a, b nav.Voxel, to [3]float32) ([][3]float32, bool) {
			return g.Search(a, b, to, 0.5, true, pureBridge, nil)
		})
		after, worstAfter := run(func(a, b nav.Voxel, to [3]float32) ([][3]float32, bool) {
			return g.Search(a, b, to, 0.5, true, pureBridge, nil)
		})
		t.Logf("%-11s %2d searches: before %8.1f ms (worst %7.1f), first run %8.1f ms, after %8.1f ms (worst %7.1f): %.1fx", m.name, len(voxels)-1,
			ms(before), ms(worstBefore), ms(first), ms(after), ms(worstAfter), float64(before)/math.Max(float64(after), 1))
	}
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
