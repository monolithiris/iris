// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"
	"time"

	"openwatch/internal/game/guidname"
)

// s89 (community reports "Volskaya kill volume, defenders spawn right side, missing" and "Placing Translocator in kill volumes"):
// Volskaya's pit north of the defenders' spawn (x -132..-76, z 70..91, the spawn at (-127.7, -1, 23.4)) has for its floor a box of
// not-walkable clip-only triangles (mask 0x1a, y -28.74..-26.30) into which the out-of-world solid under it (y -31.64..-27.64)
// reaches; the damage area's box 3 lies lower still. A body that fell in rested on the clip floor alive for ever, and a
// Translocator thrown in lay there and took Sombra in alive (Match.clipOverMarker, killvolumes.go). The edge: the floor at y 2.0
// ends at z 77.5 on x -110, the pit's clip floor begins at z 78.

// volskayaScene is a scene on Volskaya's real collision with the heroes given.
func volskayaScene(t *testing.T, who ...sceneHero) *scene {
	t.Helper()
	deps := testDeps(t)
	library := simLibrary(t, deps)
	game, ok := deps.Maps.Find(guidname.MapVolskayaIndustries, guidname.ModeAssault, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Volskaya Industries Assault in the map list")
	}
	mode := game.ModeGUID
	for i := 0; library.WorldWhenReady(guidname.MapVolskayaIndustries, game.Name, &mode) == nil; i++ {
		if i > 3000 {
			t.Fatal("no collision for Volskaya")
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
	return s
}

var volskayaPitEdge = [3]float64{-110, 4, 76.5}

// Catches: a body that walks off the edge into the pit and lands alive on its clip floor (the kill volume the report misses), or
// one that dies standing on the floor by the edge.
func TestS89VolskayaPitKillsABodyThatWalksIn(t *testing.T) {
	t.Parallel()
	s := volskayaScene(t, sceneHero{"Alpha", strikeHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	a.mover.Relocate(volskayaPitEdge)
	s.drive(1, actor{a, steady(input{})}, actor{foe, steady(input{})})
	if s.a.m.combat.IsDead(a) {
		t.Fatalf("a body standing on the floor by the pit at %v died", a.mover.Position)
	}
	for i := 0; i < 62*6 && !s.a.m.combat.IsDead(a); i++ {
		s.drive(0.016, actor{a, steady(input{forward: 127, held: true})}, actor{foe, steady(input{})})
	}
	if !s.a.m.combat.IsDead(a) {
		t.Errorf("a body that walked into the pit is alive at %v 6 s later", a.mover.Position)
	}
	// s167: since s150 the first rule a fall into the pit meets is the map record's barred height (002 asset +0x204: -12 on
	// Volskaya, Match.underBarredHeight), 14 m above the pit's clip floor (y -26.3): the body dies on its way down, once its
	// capsule middle passes the height, and the clip floor's rule takes what that height does not. Either way it dies in the
	// pit, under the edge's floor at y 2.0, not on it.
	if y, h := a.mover.Position[1], s.a.m.barredHeight; y > -20 && y > h {
		t.Errorf("the body died at y %.1f, over the map's barred height %.2f and before it reached the pit's floor (y -26.3)", y, h)
	}
}

// Catches: a Translocator thrown into the pit that stays on its clip floor and takes Sombra there (the report); what the data
// gives instead: the beacon's pools go to nothing there and it dies (0x0C1A n201 removes it), and the second press leaves Sombra
// where she stands (0x0C19 n122 reads the beacon destroyed). The control throw onto the floor by the edge still translocates her.
func TestS89TranslocatorThrownIntoTheVolskayaPitIsDestroyed(t *testing.T) {
	t.Parallel()
	throw := func(t *testing.T, pitch int) (beaconAt [3]float64, destroyed bool, before, after [3]float64, dead bool) {
		s := volskayaScene(t, sceneHero{"Alpha", sombraGUID(t), 0}, sceneHero{"Bravo", tankHero, 1})
		a, foe := s.order[0], s.order[1]
		a.mover.Relocate(volskayaPitEdge)
		aim := input{pitch: pitch}
		s.drive(0.5, actor{a, steady(aim)}, actor{foe, steady(input{})})
		aim.buttons = zBtnE
		s.drive(0.016, actor{a, steady(aim)}, actor{foe, steady(input{})})
		aim.buttons = 0
		seen := false
		for range 250 {
			s.drive(0.016, actor{a, steady(aim)}, actor{foe, steady(input{})})
			if b := beaconOf(s); b != nil {
				seen, beaconAt = true, [3]float64{b.Position.X, b.Position.Y, b.Position.Z}
			}
		}
		if !seen {
			t.Fatal("no beacon after the throw")
		}
		destroyed = beaconOf(s) == nil
		before = a.mover.Position
		s.drive(0.016, actor{a, steady(input{buttons: zBtnE})}, actor{foe, steady(input{})})
		s.drive(2, actor{a, steady(input{})}, actor{foe, steady(input{})})
		return beaconAt, destroyed, before, a.mover.Position, s.a.m.combat.IsDead(a)
	}
	t.Run("IntoThePit", func(t *testing.T) {
		t.Parallel()
		at, destroyed, before, after, dead := throw(t, 0)
		t.Logf("beacon last at %v destroyed %v; Sombra %v -> %v dead %v", at, destroyed, before, after, dead)
		if at[1] > -20 {
			t.Fatalf("the beacon stopped at %v, not in the pit", at)
		}
		if !destroyed {
			t.Errorf("the beacon stands on the pit's clip floor at %v", at)
		}
		if dx, dz := after[0]-before[0], after[2]-before[2]; dx*dx+dz*dz > 0.25 || dead {
			t.Errorf("the press after the beacon's end moved Sombra from %v to %v (dead %v)", before, after, dead)
		}
	})
	t.Run("ByTheEdge", func(t *testing.T) {
		t.Parallel()
		at, destroyed, _, after, dead := throw(t, 7000)
		if destroyed || dead {
			t.Fatalf("the beacon on the floor by the edge at %v was destroyed %v, Sombra dead %v", at, destroyed, dead)
		}
		if dx, dz := after[0]-at[0], after[2]-at[2]; dx*dx+dz*dz > 1 {
			t.Errorf("Sombra at %v after the translocate, want at the beacon %v", after, at)
		}
	})
}
