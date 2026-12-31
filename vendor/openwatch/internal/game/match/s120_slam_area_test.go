// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
)

// slamArea slams Doomfist (graph 0xB27) on the ground from 30 m out of his spawn, facing +z, with the enemies placed at the
// given offsets from where he lands (found by a slam with them far away first), over library's map; it gives the health
// each enemy lost.
func slamArea(t *testing.T, offsets [][3]float64, library func(catalog.GameMap) *collision.Library) []float64 {
	t.Helper()
	const slamBtn = 0x10
	sizes := [2]int{1, len(offsets)}
	run := func(place func(start [3]float64) [][3]float64) ([]float64, [3]float64) {
		who := []sceneHero{{"Doom", heroNamed(t, "Doomfist"), 0}}
		for range offsets {
			who = append(who, sceneHero{"Foe", tankHero, 1})
		}
		s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = library(practice(sizes)) }, who...)
		doom := s.order[0]
		s.acked = map[*Player]int{}
		s.placeFrom(doom, doom, [3]float64{0, 0, 30})
		start := doom.mover.Position
		var foes []*Player
		for i, at := range place(start) {
			foe := s.order[1+i]
			foes = append(foes, foe)
			s.placeFrom(foe, doom, [3]float64{at[0] - start[0], at[1] - start[1], at[2] - start[2]})
		}
		var idle []actor
		for _, f := range foes {
			idle = append(idle, actor{f, steady(input{})})
		}
		s.drive(0.3, append([]actor{{doom, steady(input{})}}, idle...)...)
		before := make([]float64, len(foes))
		for i, f := range foes {
			before[i] = healthOf(s, f)
		}
		var land [3]float64
		for i := range 150 {
			in := input{held: true}
			if i >= 1 && i < 4 {
				in.buttons = slamBtn
			}
			s.drive(0.016, append([]actor{{doom, steady(in)}}, idle...)...)
			for _, inst := range doom.bodyScript.Comp.Instances() {
				if inst.Graph.Index == 0xB27 && land == ([3]float64{}) && inst.State(58) != nil && inst.State(58).Active {
					land = doom.mover.Position
				}
			}
		}
		lost := make([]float64, len(foes))
		for i, f := range foes {
			lost[i] = before[i] - healthOf(s, f)
		}
		return lost, sub3(land, start)
	}
	_, leap := run(func(start [3]float64) [][3]float64 {
		far := make([][3]float64, len(offsets))
		for i := range far {
			far[i] = [3]float64{start[0] + 60 + 3*float64(i), start[1], start[2]}
		}
		return far
	})
	if leap == ([3]float64{}) {
		t.Fatal("Doomfist did not land")
	}
	lost, again := run(func(start [3]float64) [][3]float64 {
		at := make([][3]float64, len(offsets))
		for i, o := range offsets {
			at[i] = [3]float64{start[0] + leap[0] + o[0], start[1] + leap[1] + o[1], start[2] + leap[2] + o[2]}
		}
		return at
	})
	t.Logf("leap %v (second %v), lost %v", leap, again, lost)
	return lost
}

func sub3(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func slamAt(degrees, metres, up float64) [3]float64 {
	rad := degrees * math.Pi / 180
	return [3]float64{metres * math.Sin(rad), up, metres * math.Cos(rad)}
}

// Seismic Slam's wave (0B27 n95, a Shockwave of #422 m and a 60 degree cone about his facing) hits every enemy in its area at
// once, not one (user report on live 7cc6ed57): three enemies spread ahead lose health, one well outside the cone does not.
func TestSeismicSlamHitsEveryEnemyInItsArea(t *testing.T) {
	t.Parallel()
	lost := slamArea(t, [][3]float64{slamAt(0, 4, 0), slamAt(-18, 5, 0), slamAt(18, 3, 0), slamAt(70, 4, 0)},
		func(g catalog.GameMap) *collision.Library { return floorLibrary(t, g) })
	for i, l := range lost[:3] {
		if l <= 0 {
			t.Errorf("enemy %d inside the area lost nothing (lost %v)", i, lost)
		}
	}
	if lost[3] > 0 {
		t.Errorf("the enemy 70 degrees off lost %.1f", lost[3])
	}
}

// The same with one of the three standing on a 1 m step: the ground walk lets it through.
func TestSeismicSlamHitsEveryEnemyInItsAreaOverAStep(t *testing.T) {
	t.Parallel()
	// Doomfist starts at z 72.15 and lands 7.54 m on (TestSeismicSlamHitsEveryEnemyInItsArea's log): the step's top (y 2) runs
	// from 3.3 to 6.8 m ahead of the landing, the first enemy stands on it 5 m ahead, the others on the floor beside it.
	lost := slamArea(t, [][3]float64{slamAt(0, 5, 1), slamAt(-20, 2.5, 0), slamAt(20, 2.5, 0)},
		func(g catalog.GameMap) *collision.Library {
			return stageLibrary(t, g, block{50, 59, 1, 2, 83, 86.5})
		})
	for i, l := range lost {
		if l <= 0 {
			t.Errorf("enemy %d inside the area lost nothing (lost %v)", i, lost)
		}
	}
}

// A slam whose direct hit (0B27 n152, radius 1, 0.3 m ahead and 1 m up) finds no one, then one with an enemy at the landing:
// the second slam's hit must take health (glorp-doom 6218cf3db reports its ModifyHealth n154 stayed on and gave nothing).
func TestS120SlamDirectHitAfterAnEmptySlam(t *testing.T) {
	t.Parallel()
	const slamBtn = 0x10
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Doom", heroNamed(t, "Doomfist"), 0}, sceneHero{"Foe", tankHero, 1})
	doom, foe := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	s.placeFrom(doom, doom, [3]float64{0, 0, 30})
	s.placeFrom(foe, doom, [3]float64{60, 0, 0})
	idle := actor{foe, steady(input{})}
	var lost [2]float64
	for k := range 2 {
		start := doom.mover.Position
		if k == 1 {
			s.placeFrom(foe, doom, [3]float64{0, 0, 7.537 + 0.6})
		}
		before := healthOf(s, foe)
		for i := range 500 { // longer than the slam's cooldown
			in := input{held: true}
			if i >= 1 && i < 4 {
				in.buttons = slamBtn
			}
			s.drive(0.016, actor{doom, steady(in)}, idle)
		}
		lost[k] = before - healthOf(s, foe)
		t.Logf("slam %d from %v: lost %.1f, foe at %v", k+1, start, lost[k], foe.mover.Position)
		s.placeFrom(doom, doom, [3]float64{start[0] - doom.mover.Position[0], 0, start[2] - doom.mover.Position[2]})
	}
	if lost[0] != 0 || lost[1] <= 0 {
		t.Errorf("lost %v; want nothing from the empty slam, then the direct hit's damage", lost)
	}
}
