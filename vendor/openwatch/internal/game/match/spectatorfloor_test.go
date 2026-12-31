// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"
	"time"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
)

// hybridScene is a scene on a Hybrid map's real collision with the heroes given, and that collision.
func hybridScene(t *testing.T, mapGUID uint64, who ...sceneHero) (*scene, *collision.World) {
	t.Helper()
	deps := testDeps(t)
	library := simLibrary(t, deps)
	game, ok := deps.Maps.Find(mapGUID, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skipf("map %016X has no Hybrid in the map list", mapGUID)
	}
	mode := game.ModeGUID
	w := library.WorldWhenReady(mapGUID, game.Name, &mode)
	for i := 0; w == nil; i++ {
		if i > 3000 {
			t.Fatalf("no collision for %s", game.Name)
		}
		time.Sleep(100 * time.Millisecond)
		w = library.WorldWhenReady(mapGUID, game.Name, &mode)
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
	return s, w
}

// openColumn is the feet of a body 2 m over the top of one of the map's spectator floors, where no ground lies within 40 m under
// it, nor 1 m to each side; false for no such column.
func openColumn(w *collision.World) ([3]float64, bool) {
	for _, box := range w.Solids() {
		if feet, found := openColumnIn(w, box); found {
			return feet, true
		}
	}
	return [3]float64{}, false
}

// openColumnIn is openColumn over the one floor box.
func openColumnIn(w *collision.World, box collision.Solid) ([3]float64, bool) {
	top := box.Max[1]
	for x := box.Min[0] + 2; x < box.Max[0]-2; x++ {
	column:
		for z := box.Min[2] + 2; z < box.Max[2]-2; z++ {
			for _, d := range [][2]float64{{0, 0}, {1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
				_, met := w.Ground(x+d[0], z+d[1], top+4, top-40, collision.Mover)
				if met || !box.Inside([3]float64{x + d[0], top - 0.1, z + d[1]}) {
					continue column
				}
			}
			return [3]float64{x, top + 2, z}, true
		}
	}
	return [3]float64{}, false
}

// Catches (#761): a body that falls past an edge killed in the air by the floor of the spectator's camera (collision.Solid),
// metres above the place where the map's own zones kill. King's Row has no damage area: its lowest height (-18) kills.
func TestAFallGoesThroughTheSpectatorsFloor(t *testing.T) {
	t.Parallel()
	s, w := hybridScene(t, guidname.MapKingsRow, sceneHero{"Alpha", strikeHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	feet, found := openColumn(w)
	if !found {
		t.Fatal("King's Row has no open column over a spectator floor")
	}
	a.mover.Relocate(feet)
	for i := 0; i < 62*4 && !s.a.m.combat.IsDead(a); i++ {
		s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
	}
	y, height := a.mover.Position[1], s.a.m.barredHeight
	if !s.a.m.combat.IsDead(a) {
		t.Fatalf("a body that fell from %v is alive at y %.1f, 4 s later", feet, y)
	}
	if y > height {
		t.Errorf("the body died at y %.1f, over the map's lowest height %.1f: it fell from %v", y, height, feet)
	}
}

// Catches (review of #770): a push off Nepal's edges that no longer counts, because the body falls up to 236 m past the camera's
// floor before the map kills it, later than the push window.
func TestAPushIntoADeepPitStillCounts(t *testing.T) {
	t.Parallel()
	s := s115MapScene(t, guidname.MapNepal, guidname.ModeControl, "Control", sceneHero{"Alpha", strikeHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	w := a.mover.World()
	falls := 0
	for _, box := range w.Solids() {
		feet, found := openColumnIn(w, box)
		if !found {
			continue
		}
		falls++
		for i := 0; i < 62*30 && s.a.m.combat.IsDead(a); i++ { // back from the last fall
			s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
		}
		a.mover.Relocate(feet)
		s.a.pushOn(a, foe, 0)
		var by combat.Combatant
		for i := 0; i < 62*12 && !s.a.m.combat.IsDead(a); i++ {
			by = s.a.pusherOf(a)
			s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
		}
		if y := a.mover.Position[1]; !s.a.m.combat.IsDead(a) || by != combat.Combatant(foe) || y < box.Max[1]-20 {
			t.Errorf("a push off at %v: dead %v at y %.1f (the floor's top %.1f), the kill is %v's", feet, s.a.m.combat.IsDead(a), y, box.Max[1], by)
		}
	}
	if falls == 0 {
		t.Fatal("Nepal has no open column over a spectator floor")
	}
	t.Logf("%d falls", falls)
}

// Catches (review of #770): a body left alive on the rocks under Oasis' University, on a slope it cannot stand on.
func TestABodyOnTheRocksUnderUniversityDies(t *testing.T) {
	t.Parallel()
	s := s115MapScene(t, guidname.MapOasis, guidname.ModeControl, "Control", sceneHero{"Alpha", strikeHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	for _, feet := range [][3]float64{{-161, 8, 65}, {-153.8, 8, 65}} {
		for i := 0; i < 62*30 && s.a.m.combat.IsDead(a); i++ {
			s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
		}
		a.mover.Relocate(feet)
		for i := 0; i < 62*8 && !s.a.m.combat.IsDead(a); i++ {
			s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
		}
		if !s.a.m.combat.IsDead(a) {
			t.Errorf("a body dropped at %v is alive at %v, in the air %v", feet, a.mover.Position, a.mover.Airborne())
		}
	}
}
