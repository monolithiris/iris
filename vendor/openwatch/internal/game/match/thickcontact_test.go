// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/query"
)

// Catches: a thick cast meeting a body reported the swept sphere's centre as its hit point. The client's RayCast
// writes the result's +0, the shape cast's contact point on the met shape (contacts.CastResult.Point), so a 0.7 m sphere cast
// down onto an enemy's head reports the top of the head, 0.7 m under the centre.
func TestAThickCastsHitPointIsOnTheBodysSurface(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroNamed(t, "Doomfist"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{5, 0, 0})
	s.drive(0.3, actor{a, steady(input{})}, actor{foe, steady(input{})})
	c, ok := s.a.m.scriptCollision().(driverCollision)
	if !ok {
		t.Fatal("no script collision")
	}
	f := foe.mover.Position
	origin := [3]float64{f[0], f[1] + 3.5, f[2]}
	hit, met := c.RayHitEntities(origin, [3]float64{0, -1, 0}, 3.5, 0.7, 0x1F9F, guidname.FilterSnap, a.body, nil, true)
	if !met || hit.Object != foe.body {
		t.Fatalf("the cast met %#x (%v) at %.3f, want the enemy %#x", hit.Object, met, hit.Distance, foe.body)
	}
	centre := origin[1] - hit.Distance
	if !hit.Contacted || math.Abs(hit.Contact[1]-(centre-0.7)) > 1e-6 || math.Abs(hit.Contact[0]-f[0]) > 1e-6 {
		t.Errorf("hit point %v (contacted %v), want the head top %.3f under the centre %.3f", hit.Contact, hit.Contacted, centre-0.7, centre)
	}
}

// Catches: a cast the player's own body runs in his command meeting the other bodies where the server has them now. The client's
// RayCast opens no rewind scope, so it meets them where his client holds them for the command's view: a
// running enemy stands behind its newest place.
func TestAPlayersCastMeetsTheOthersWhereHisClientDrewThem(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroNamed(t, "Doomfist"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(foe, a, [3]float64{5, 0, 0})
	s.drive(1, actor{a, steady(input{})}, actor{foe, steady(input{forward: 127})})
	if a.lastCommand == nil {
		t.Fatal("no command ran")
	}
	command := *a.lastCommand
	command.Extra = 800 // the client drew the others 0.8 s before the command's frame
	a.lastCommand, a.inCommand = &command, true
	defer func() { a.inCommand = false }()
	place := func(list []query.Facts) ([3]float64, bool) {
		for _, f := range list {
			if f.Entity == foe.body {
				return f.Position, true
			}
		}
		return [3]float64{}, false
	}
	now, ok1 := place(searchWorld{s.a.m}.Candidates())
	seen, ok2 := place(s.a.m.castCandidates(a.body))
	if !ok1 || !ok2 {
		t.Fatal("the enemy is no candidate")
	}
	if d := math.Hypot(now[0]-seen[0], now[2]-seen[2]); d < 0.3 {
		t.Errorf("the cast sees the running enemy at %v, %.3f m from its newest place %v, want it drawn behind", seen, d, now)
	}
}

// Catches: a thick cast tested against the map as a plain ray from the sphere's centre. The client's RayCast puts its radius
// (+0x1A0) into the world query as a sphere for the scene sweep
// , so a 0.5 m sphere passing 0.3 m beside a wall's end meets the end the ray misses, and one that starts 3e-5 m into
// the floor meets it at once with the contact on the triangle's 1 cm skin (MEASURED, gap-thickcast-map: the client's 0.01).
func TestAThickCastSweepsItsSphereThroughTheMap(t *testing.T) {
	t.Parallel()
	const x, z = 100.0, 100.0 // the wall's end: a slab from x - 20 to x, y 1..10, across z = z
	quad := [4][3]float64{{x - 20, 1, z}, {x, 1, z}, {x, 10, z}, {x - 20, 10, z}}
	tri := func(a, b, c [3]float64) collision.Triangle9 {
		return collision.Triangle9{a[0], a[1], a[2], b[0], b[1], b[2], c[0], c[1], c[2]}
	}
	wall := []collision.Triangle9{tri(quad[0], quad[1], quad[2]), tri(quad[0], quad[2], quad[3]), tri(quad[0], quad[2], quad[1]), tri(quad[0], quad[3], quad[2])}
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = solidLibrary(t, practice(sizes), wall) }, sceneHero{"Alpha", tankHero, 0})
	a := s.order[0]
	s.drive(0.1, actor{a, steady(input{})})
	c, ok := s.a.m.scriptCollision().(driverCollision)
	if !ok {
		t.Fatal("no script collision")
	}
	const asset = 0x0690000000000016
	origin := [3]float64{x + 0.3, 3, z - 5}
	if _, met := c.RayHitEntities(origin, [3]float64{0, 0, 1}, 10, 0, 0, asset, a.body, nil, true); met {
		t.Fatal("the ray met the wall it passes beside")
	}
	hit, met := c.RayHitEntities(origin, [3]float64{0, 0, 1}, 10, 0.5, 0, asset, a.body, nil, true)
	if !met || math.Abs(hit.Distance-4.6) > 0.02 {
		t.Fatalf("the 0.5 m sphere met the wall's end %v at %.3f m, want about 4.6 (0.4 m short of its plane)", met, hit.Distance)
	}
	if !hit.Contacted || math.Abs(hit.Contact[0]-x) > 0.02 || math.Abs(hit.Contact[2]-z) > 0.02 {
		t.Errorf("contact %v (contacted %v), want on the wall's end (%.1f, _, %.1f)", hit.Contact, hit.Contacted, x, z)
	}
	if n := hit.Surface; n[0] <= 0 || n[2] >= 0 {
		t.Errorf("normal %v, want from the edge toward the sphere's centre (+x, -z)", n)
	}
	start := [3]float64{x - 40, 1 + 0.7 - 3e-5, z - 40} // the Meteor Strike landing's sphere: 3e-5 m into the floor (top y = 1)
	hit, met = c.RayHitEntities(start, [3]float64{0, -1, 0}, 1.4, 0.7, 0, asset, a.body, nil, true)
	if !met || hit.Distance != 0 || !hit.Contacted || math.Abs(hit.Contact[1]-1.01) > 1e-4 {
		t.Errorf("the sphere in the floor met it %v at %.5f m, contact %v (%v), want at 0 on the skin y 1.01", met, hit.Distance, hit.Contact, hit.Contacted)
	}
}
