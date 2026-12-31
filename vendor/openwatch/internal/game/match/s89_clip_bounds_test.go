// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
	"time"

	"openwatch/internal/game/collision"
)

// s89 follow-up: the clip-over-marker kill (Match.clipOverMarker) must kill nobody in bounds. On the maps where the 2-m census
// of the 19 Vs AI maps found a flat clip-over-marker face beside a walkable floor at its height (Junkertown y -16.1, Busan
// (194, -9.9, 268), Gibraltar (98, -4.8, 56), Volskaya's pit; King's Row (-138, -4.1, 26), where the rule now fires nowhere), every
// such floor is either inside a kill marker itself (Junkertown: kill volume 942 or the solid y -19.2..-15.2; Busan: the solid
// y -11.9..-7.9), so a body there dies already, or no walk over the navigation joins it to either team's spawn (Gibraltar's: a
// ledge on the cliff under the town, 4 m below and 8 m out from the walkway at y -0.9, over clip slopes that fall to the solid
// at y -11.7; Volskaya's pit). Catches: a clip-over-marker face beside a floor a player walks to from a spawn, outside every
// marker. The walk is checked to join the two spawns, so a navigation that joins nothing cannot pass the test.
func TestS89ClipOverMarkerFloorsAreOutOfBounds(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	library := simLibrary(t, deps)
	for _, name := range []string{"junkertown", "kings", "busan", "gibraltar", "volskaya"} {
		mm := simMaps[name]
		game, _ := deps.Maps.Find(mm[0], mm[1], "", false, []int{1, 1})
		mode := game.ModeGUID
		for i := 0; library.WorldWhenReady(mm[0], game.Name, &mode) == nil && i < 3000; i++ {
			time.Sleep(100 * time.Millisecond)
		}
		a := newBenchWith(t, game, func(d *Deps) { d.Collision = library })
		ps := []*Player{a.join(1, "blue", 0), a.join(2, "red", 1)}
		for _, p := range ps {
			a.spawn(p)
			a.pick(p, strikeHero)
		}
		a.run(1)
		pastAssemble(a, ps[0])
		m := a.m
		w := m.baseWorld()
		g := library.NavigationNow(mm[0]) // the match's own lookup only starts the load (Library.Navigation)
		spawns := [][3]float32{}
		for _, p := range ps {
			q := p.mover.Position
			spawns = append(spawns, [3]float32{float32(q[0]), float32(q[1]), float32(q[2])})
		}
		if g == nil {
			t.Fatalf("%s: no navigation", name)
		}
		if _, joined := g.Path(spawns[0], spawns[1], 0); !joined {
			t.Fatalf("%s: no walk joins the two spawns %v", name, spawns)
		}
		type rect struct{ lo, hi [3]float64 }
		var rs []rect
		for _, s := range w.Solids() {
			rs = append(rs, rect{s.Min, s.Max})
		}
		for _, v := range m.volumes {
			for _, b := range v.Boxes {
				r := math.Sqrt(b.Half[0]*b.Half[0] + b.Half[2]*b.Half[2])
				rs = append(rs, rect{[3]float64{b.Centre[0] - r, b.Centre[1] - b.Half[1], b.Centre[2] - r}, [3]float64{b.Centre[0] + r, b.Centre[1] + b.Half[1], b.Centre[2] + r}})
			}
		}
		seen := map[[2]int]bool{}
		flat, beside, reach := 0, 0, 0
		for _, r := range rs {
			for x := math.Floor(r.lo[0]/2) * 2; x <= r.hi[0]; x += 2 {
				for z := math.Floor(r.lo[2]/2) * 2; z <= r.hi[2]; z += 2 {
					k := [2]int{int(x), int(z)}
					if seen[k] {
						continue
					}
					seen[k] = true
					y := r.hi[1] + 15
					for n := 0; n < 12; n++ {
						d, tri, hit := w.RayHit([3]float64{x, y, z}, [3]float64{0, -1, 0}, y-(r.lo[1]-1), collision.Mover, nil)
						if !hit {
							break
						}
						y -= d + 0.02
						if !m.clipOnlyNotGround(tri.Mask, tri.Surface) || m.clipOverMarker([3]float64{x, y + 0.02, z}) == "" {
							continue
						}
						flat++
						for _, o := range [][2]float64{{2, 0}, {-2, 0}, {0, 2}, {0, -2}, {1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
							d2, t2, h2 := w.RayHit([3]float64{x + o[0], y + 1.5, z + o[1]}, [3]float64{0, -1, 0}, 3, collision.Mover, nil)
							fy := y + 1.5 - d2
							if !h2 || t2.Surface&collision.NotGround != 0 || t2.Mask&^m.clipOnly() == 0 || math.Abs(fy-y) > 1 {
								continue
							}
							beside++
							at := [3]float32{float32(x + o[0]), float32(fy + 0.1), float32(z + o[1])}
							inMarker := m.inKillMarker([3]float64{x + o[0], fy + 0.05, z + o[1]})
							ok := false
							if g != nil {
								for _, s := range spawns {
									if _, found := g.Path(at, s, 0); found {
										ok = true
									}
								}
							}
							if ok && inMarker == "" {
								reach++
								t.Errorf("%s: the clip-over-marker face at (%.0f, %.1f, %.0f) lies beside the floor (%.0f, %.1f, %.0f), mask 0x%x, which a walk joins to a spawn",
									name, x, y, z, x+o[0], fy, z+o[1], t2.Mask)
							}
							break
						}
						break
					}
				}
			}
		}
		t.Logf("%s: clip-over-marker faces %d, beside a walkable floor %d, of them in bounds %d", name, flat, beside, reach)
	}
}
