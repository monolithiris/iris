// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"math"
	"math/rand"
	"slices"
	"sync"
	"testing"
	"time"
)

// A box NearBox says is empty holds no hit for any ray that stays in it, what a walking bot's rays skip on (bots.clearOf). The world has
// small faces, faces that span many columns, a catch plane too big for the grid, and faces that stop only the shots.
func TestNearBoxMeansTheRaysInsideItMiss(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	w := boxesWorld(rng)

	const reach = 0.5
	empty, near, hits := 0, 0, 0
	for range 20000 {
		x, y, z := rng.Float64()*200-100, rng.Float64()*6, rng.Float64()*200-100
		const margin = 1e-6
		says := w.NearBox([3]float64{x - reach - margin, y - margin, z - reach - margin}, [3]float64{x + reach + margin, y + margin, z + reach + margin}, Mover)
		if says {
			near++
		} else {
			empty++
		}
		for i := range 16 {
			a := float64(i) * math.Pi / 8
			if d, _, hit := w.RayHit([3]float64{x, y, z}, [3]float64{math.Sin(a), 0, math.Cos(a)}, reach, Mover, nil); hit {
				hits++
				if !says {
					t.Fatalf("at (%g, %g, %g) the box is said to be empty and the ray of way %d hits at %g", x, y, z, i, d)
				}
			}
		}
	}
	if empty == 0 || near == 0 || hits == 0 {
		t.Fatalf("the world does not try both: %d empty, %d near, %d hits", empty, near, hits)
	}
	t.Logf("%d empty, %d near, %d hits", empty, near, hits)
}

// A pinned view (World.Pinned) answers every ray, ground and box as the shared view, the map's and the overlay's parts of a ray and
// a box together as RayHit and NearBox, and the ground's read of one or two height buckets (mapGround) as a read of every triangle
// of the column: the training bots' way searches ask them (Match.wayView, floor.keptPassage). The world's 200 m hold columns that share a pinned slot (64 m apart), and two categories ask the same columns.
func TestAPinnedViewAndTheGroundsBucketsAnswerAsTheWholeColumn(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	w := boxesWorld(rng)
	pinned := w.Pinned()
	plainGround := func(x, z, top, bottom float64, category int) (Ground, bool) {
		best := math.Inf(-1)
		var hit *triangle
		for _, tr := range w.sharedStopping(int(math.Floor(x/cell)), int(math.Floor(z/cell)), category).tris {
			best, hit = groundTry(tr, x, z, top, bottom, best, hit)
		}
		if hit == nil {
			return Ground{}, false
		}
		return newGround(best, hit), true
	}
	categories := []int{Mover, int(Team0|Team1) << 4}
	grounds, rays, near := 0, 0, 0
	for n := range 40000 {
		category := categories[n%2]
		x, y, z := rng.Float64()*200-100, rng.Float64()*7-.5, rng.Float64()*200-100
		span := []float64{.2, .75, 1.5, 3, 8}[n%5]
		want, wantOK := plainGround(x, z, y, y-span, category)
		if got, ok := w.mapGround(x, z, y, y-span, category); got != want || ok != wantOK {
			t.Fatalf("ground at (%g, %g) from %g to %g: %+v %v, every triangle %+v %v", x, z, y, y-span, got, ok, want, wantOK)
		}
		if got, ok := pinned.Ground(x, z, y, y-span, category); got != want || ok != wantOK {
			t.Fatalf("pinned ground at (%g, %g) from %g to %g: %+v %v, shared %+v %v", x, z, y, y-span, got, ok, want, wantOK)
		}
		if wantOK {
			grounds++
		}
		a, up := rng.Float64()*2*math.Pi, []float64{0, 0, .3, -.6}[n%4]
		direction := [3]float64{math.Sin(a), up, math.Cos(a)}
		length := rng.Float64() * 12
		wd, wt, wok := w.RayHit([3]float64{x, y, z}, direction, length, category, nil)
		if pd, pt, pok := pinned.RayHit([3]float64{x, y, z}, direction, length, category, nil); pd != wd || pt != wt || pok != wok {
			t.Fatalf("pinned ray from (%g, %g, %g) along %v for %g: %g %+v %v, shared %g %+v %v", x, y, z, direction, length, pd, pt, pok, wd, wt, wok)
		}
		if parts := pinned.MapRayMeets([3]float64{x, y, z}, direction, length, category) || pinned.OverlayRayMeets([3]float64{x, y, z}, direction, length, category); parts != wok {
			t.Fatalf("ray from (%g, %g, %g) along %v for %g: its parts meet %v, RayHit %v", x, y, z, direction, length, parts, wok)
		}
		if wok {
			rays++
		}
		low, high := [3]float64{x - 1, y - .5, z - 1}, [3]float64{x + 1 + 3*rng.Float64(), y + .7, z + 1}
		says := w.NearBox(low, high, category)
		if pinned.NearBox(low, high, category) != says || (pinned.MapNearBox(low, high, category) || pinned.OverlayNearBox(low, high, category)) != says {
			t.Fatalf("box %v to %v: the pinned view or the parts differ from NearBox %v", low, high, says)
		}
		if says {
			near++
		}
	}
	if grounds == 0 || rays == 0 || near == 0 {
		t.Fatalf("the world does not try them: %d grounds, %d rays, %d near boxes", grounds, rays, near)
	}
	t.Logf("%d grounds, %d rays, %d near boxes", grounds, rays, near)
}

// The matches on a map ask its columns at once: each gets the column's own triangles, through the evictions of more columns than are
// kept (cellCache), and no more than that stay.
func TestMatchesAskingTheColumnsAtOnceGetEachColumnsOwn(t *testing.T) {
	w := boxesWorld(rand.New(rand.NewSource(13)))
	categories := []int{Mover, int(Team0|Team1) << 4}
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Go(func() {
			rng := rand.New(rand.NewSource(int64(g)))
			for range 20000 {
				i, j, category := rng.Intn(100)-50, rng.Intn(100)-50, categories[rng.Intn(2)]
				var want []*triangle
				for _, n := range w.grid[columnKey{i, j}] {
					if int(w.tris[n].mask)&category != 0 {
						want = append(want, &w.tris[n])
					}
				}
				for _, tr := range w.bigTri {
					if int(tr.mask)&category != 0 {
						want = append(want, tr)
					}
				}
				if got := w.sharedStopping(i, j, category); got.category != category || !slices.Equal(got.tris, want) {
					t.Errorf("column %d, %d of category %#x: %d triangles, want %d", i, j, category, len(got.tris), len(want))
					return
				}
			}
		})
	}
	wg.Wait()
	if len(w.columns) != cellCache || w.order.Len() != cellCache {
		t.Errorf("%d columns kept and %d in order, want %d", len(w.columns), w.order.Len(), cellCache)
	}
	for n := range w.found {
		if e := w.found[n].Load(); e != nil && (w.columns[e.key] == nil || w.columns[e.key].Value != e) {
			t.Fatalf("column %v is found although it is not kept", e.key)
		}
	}
}

// A match that makes a column does not hold up those that ask for one that is made (worldData.found).
func TestAMadeColumnIsFoundWhileAnotherIsMade(t *testing.T) {
	w := boxesWorld(rand.New(rand.NewSource(13)))
	want := w.sharedStopping(3, -5, Mover)
	w.mu.Lock()
	defer w.mu.Unlock()
	got := make(chan stopping, 1)
	go func() { got <- w.sharedStopping(3, -5, Mover) }()
	select {
	case s := <-got:
		if !slices.Equal(s.tris, want.tris) {
			t.Errorf("%d triangles, want %d", len(s.tris), len(want.tris))
		}
	case <-time.After(5 * time.Second):
		t.Error("it waits for the lock")
	}
}

// boxesWorld is a world of 3000 small faces and 300 that span many columns over 200 m and 6 m of height, 300 faces that stop only
// the shots, and a catch plane too big for the grid.
func boxesWorld(rng *rand.Rand) *World {
	var triangles []Triangle9
	var masks []uint16
	add := func(size float64, mask uint16) {
		x, y, z := rng.Float64()*200-100, rng.Float64()*6, rng.Float64()*200-100
		tri := Triangle9{x, y, z}
		for i := 3; i < 9; i += 3 {
			tri[i], tri[i+1], tri[i+2] = x+(rng.Float64()-.5)*size, y+(rng.Float64()-.5)*size, z+(rng.Float64()-.5)*size
		}
		triangles, masks = append(triangles, tri), append(masks, mask)
	}
	for range 3000 {
		add(2, uint16(Mover))
	}
	for range 300 {
		add(12, uint16(Mover))
	}
	for range 300 {
		add(4, uint16(Team0|Team1)<<4) // a category no Mover ray asks about
	}
	triangles = append(triangles, Triangle9{-500, -5, -500, 500, -5, -500, 0, -5, 500})
	masks = append(masks, uint16(Mover))
	return NewWorld(triangles, masks, make([]uint16, len(masks)), "boxes", nil)
}
