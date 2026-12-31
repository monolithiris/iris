// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
)

// s115MapScene is a scene on a map's real collision with the heroes given.
func s115MapScene(t *testing.T, mapGUID, modeGUID uint64, modeName string, who ...sceneHero) *scene {
	t.Helper()
	deps := testDeps(t)
	library := simLibrary(t, deps)
	game, ok := deps.Maps.Find(mapGUID, modeGUID, modeName, false, []int{1, 1})
	if !ok {
		t.Skipf("no map %x in the map list", mapGUID)
	}
	mode := game.ModeGUID
	for i := 0; library.WorldWhenReady(mapGUID, game.Name, &mode) == nil; i++ {
		if i > 3000 {
			t.Fatalf("no collision for %x", mapGUID)
		}
		time.Sleep(100 * time.Millisecond)
	}
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Collision = library }), frames: map[*Player]uint32{}}
	for i, h := range who {
		s.order = append(s.order, s.a.join(uint64(i+1), h.name, h.team))
	}
	for _, p := range s.order {
		s.a.spawn(p)
	}
	for i, h := range who {
		s.a.pick(s.order[i], h.hero)
	}
	s.a.run(1)
	pastAssemble(s.a, s.order[0])
	if modeName == "Control" {
		// the setup's guard (0xC5A n5, n11, n12) tells a body of its team outside the team's spawn rooms to come back (0x5D1) every
		// 1.5 s while the setup lasts, so a body put on a ledge is moved only once the round plays
		for i := 0; i < 40*62 && modeStage(s.a) == stageSetup; i++ {
			s.a.skipIdle(s.order[0], stageSetup)
			s.a.step()
		}
		if modeStage(s.a) == stageSetup {
			t.Fatal("the mode graph is still in its setup stage 40 s on")
		}
	}
	return s
}

type s115Ledge struct {
	floor [3]float64
	in    input
	top   float64
}

// s115Ledges are floors 6 m beside a column open to a lethal volume's top from above, with the steering toward the column.
func s115Ledges(s *scene, most int) []s115Ledge {
	w := s.a.m.baseWorld()
	var out []s115Ledge
	for _, v := range s.a.m.volumes {
		for _, b := range v.Boxes {
			top := b.Centre[1] + b.Half[1]
			if b.Rotation != [4]float64{0, 0, 0, 1} {
				continue
			}
			for x := b.Centre[0] - b.Half[0] + 2; x < b.Centre[0]+b.Half[0]-2; x += 4 {
				for z := b.Centre[2] - b.Half[2] + 2; z < b.Centre[2]+b.Half[2]-2; z += 4 {
					if _, _, ok := w.RayHit([3]float64{x, top + 40, z}, [3]float64{0, -1, 0}, 41, 0x18, nil); ok {
						continue
					}
					for _, o := range []struct {
						d  [2]float64
						in input
					}{{[2]float64{6, 0}, input{side: 127}}, {[2]float64{-6, 0}, input{side: -127}}, {[2]float64{0, -6}, input{forward: 127}}, {[2]float64{0, 6}, input{forward: -127}}} {
						d, tri, ok := w.RayHit([3]float64{x + o.d[0], top + 40, z + o.d[1]}, [3]float64{0, -1, 0}, 41, 0x18, nil)
						if ok && tri.Surface&1 == 0 && top+40-d > top+1 && top+40-d < top+15 {
							out = append(out, s115Ledge{[3]float64{x + o.d[0], top + 40 - d + 0.3, z + o.d[1]}, o.in, top})
							if len(out) >= most {
								return out
							}
							break
						}
					}
				}
			}
		}
	}
	return out
}

// s115 (user report: Doomfist dies to kill volumes in Meteor Strike). Catches: the top-down view of Meteor Strike (0xC51 n330,
// STUStatescriptStateMoveAsColumn, the client's mover class 13) letting the body down into a damage area, or the server killing it there. The class's
// step raises its floor to where the way down enters a damage area the query counts (mover.topDownStep): the
// body rides the area's top, on Ilios, Nepal and Lijiang, and stays alive while the view lasts.
func TestS115MeteorTopDownOverAreas(t *testing.T) {
	t.Parallel()
	for _, mg := range [][2]uint64{{guidname.MapIlios, guidname.ModeControl}, {guidname.MapNepal, guidname.ModeControl}, {guidname.MapLijiangTower, guidname.ModeControl}} {
		held := 0
		probe := s115MapScene(t, mg[0], mg[1], "Control", sceneHero{"Alpha", guidname.HeroDoomfist, 0}, sceneHero{"Bravo", tankHero, 1})
		for _, l := range s115Ledges(probe, 4) {
			s := s115MapScene(t, mg[0], mg[1], "Control", sceneHero{"Alpha", guidname.HeroDoomfist, 0}, sceneHero{"Bravo", tankHero, 1})
			a, foe := s.order[0], s.order[1]
			idle := actor{foe, steady(input{})}
			a.mover.Relocate(l.floor)
			s.drive(0.5, actor{a, steady(input{})}, idle)
			if _, err := s.a.m.FillUltimate(a, 1); err != nil {
				t.Fatal(err)
			}
			s.drive(0.05, actor{a, steady(input{held: true, buttons: btnUltimate})}, idle)
			died := -1
			for i := 0; i < 150 && died < 0; i++ {
				in := input{held: true}
				if i > 40 && i < 100 {
					in = l.in
					in.held = true
				}
				s.drive(0.016, actor{a, steady(in)}, idle)
				if s.a.m.combat.IsDead(a) {
					died = i
				}
			}
			t.Logf("map %x ledge %v top %.4f: top-down end pos %v topdown %v died at tick %d", mg[0], l.floor, l.top, a.mover.Position, a.mover.TopDown(), died)
			if died >= 0 || !a.mover.TopDown() {
				t.Errorf("map %x: Doomfist steered from %v over a damage area died in the top-down view (tick %d, at %v)", mg[0], l.floor, died, a.mover.Position)
			}
			if y := a.mover.Position[1]; y < l.top {
				t.Errorf("map %x: the top-down body is at y %.4f, under the damage area's top %.4f", mg[0], y, l.top)
			}
			if math.Abs(a.mover.Position[1]-l.top) < 0.01 {
				held++
			}
		}
		if held == 0 {
			t.Errorf("map %x: no ledge took the top-down body over a damage area's top", mg[0])
		}
	}
}
