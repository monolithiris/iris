// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"math/rand"
	"testing"

	"openwatch/internal/game/aimstat"
	"openwatch/internal/game/collision"
	"openwatch/internal/vec"
)

// wallWorld is a map with one wall plane across z = wall.
type wallWorld struct{ z float64 }

func (w wallWorld) RayHit(origin, dir [3]float64, length float64, _ int, _ func(collision.TriInfo) bool) (float64, collision.TriInfo, bool) {
	if dir[2] <= 0 {
		return 0, collision.TriInfo{}, false
	}
	d := (w.z - origin[2]) / dir[2]
	return d, collision.TriInfo{}, d >= 0 && d <= length
}

// The aim's view of an enemy: on it when the ray is inside its capsule, the angle to its nearest aim point, out of view behind
// a wall, and out of view when behind the player.
func TestAimSeesAnEnemy(t *testing.T) {
	t.Parallel()
	c := &Combat{}
	enemy := Target{Entity: 9, Feet: Vec{0, 0, 20}, Height: 1.8, Radius: 0.4, Eye: 1.6}
	eye := Vec{0, 1.6, 0}
	on := c.aimSee(nil, &enemy, eye, Aim(0, 0), 0, nil, nil, new(collision.Wall))
	if !on.On || !on.InView || on.Offset > 0.06 || on.ID != 9 {
		t.Fatalf("aim at the head: %+v", on)
	}
	off := c.aimSee(nil, &enemy, eye, Aim(2000, 0), 0, nil, nil, new(collision.Wall)) // 11 degrees to the side
	if off.On || !off.InView || off.Offset < 0.15 || off.Offset > 0.25 {
		t.Fatalf("aim 11 degrees off: %+v", off)
	}
	if hidden := c.aimSee(nil, &enemy, eye, Aim(0, 0), 0, wallWorld{z: 10}, nil, new(collision.Wall)); hidden.InView {
		t.Fatalf("a wall between, still in view: %+v", hidden)
	}
	if behind := c.aimSee(nil, &enemy, eye, Aim(32768, 0), 0, nil, nil, new(collision.Wall)); behind.InView || behind.On {
		t.Fatalf("aim the other way: %+v", behind)
	}
}

// aimOffsetBefore and aimSeeBefore are aimOffset and aimSee before the cuts (an angle for every aim point, one ray through the
// map and the objects together), kept to hold the new ones to the same answers.
func aimOffsetBefore(t *Target, eye, aim Vec) float64 {
	best := math.Inf(1)
	try := func(p Vec) {
		d := vec.Sub(p, eye)
		length := vec.Length(d)
		if length < 1e-6 {
			best = 0
			return
		}
		cos := (d[0]*aim[0] + d[1]*aim[1] + d[2]*aim[2]) / length
		best = math.Min(best, math.Acos(math.Max(-1, math.Min(1, cos))))
	}
	a, b := t.Segment()
	try(Vec{(a[0] + b[0]) / 2, (a[1] + b[1]) / 2, (a[2] + b[2]) / 2})
	try(Vec{t.Feet[0], t.Feet[1] + t.Eye - 0.1, t.Feet[2]})
	turned := t.Turn != ([4]float64{})
	var s, c float64
	if !turned && len(t.Volumes) > 0 {
		s, c = math.Sin(t.Yaw), math.Cos(t.Yaw)
	}
	toWorld := func(m Vec) Vec {
		if turned {
			return t.fromFeet(rotated(t.Turn, m))
		}
		return t.fromFeet(yawed(s, c, m))
	}
	for i := range t.Volumes {
		v := &t.Volumes[i]
		if len(v.Planes) > 0 || len(v.Triangles) > 0 {
			continue
		}
		wa, wb := toWorld(v.A), toWorld(v.B)
		try(Vec{(wa[0] + wb[0]) / 2, (wa[1] + wb[1]) / 2, (wa[2] + wb[2]) / 2})
	}
	return best
}

func (c *Combat) aimSeeBefore(t *Target, eye, aim Vec, view float64, world Collision) aimstat.Seen {
	s := c.seen(*t, view)
	offset := aimOffsetBefore(&s, eye, aim)
	seen := aimstat.Seen{ID: t.Entity, Offset: float32(offset)}
	if offset < aimViewHalf {
		if toward, length := aimToward(&s, eye); length > 0 {
			if world != nil {
				wall, hit := RayWorldIn(world, eye, toward, length, collision.Shots)
				seen.InView = !hit || wall >= length-s.Radius
			} else {
				seen.InView = true
			}
		}
	}
	if offset < aimNear {
		_, _, seen.On = s.Trace(eye, aim, aimOnReach)
	}
	return seen
}

// overlayOf is a collision overlay of a world's triangles (the match's objects).
type overlayOf struct{ w *collision.World }

func (o overlayOf) Ray(origin, direction [3]float64, length float64, category int) (float64, collision.TriInfo, bool) {
	return o.w.RayHit(origin, direction, length, category, nil)
}

// The aim's view of an enemy is the same, bit for bit, as before its cuts: the angle taken only of the aim points that can be the
// nearest, the objects' layer asked alone and only when no wall of the map hides the enemy, and no angle taken of an enemy whose aim
// points are all surely past aimViewHalf (aimBeyond): its offset is aimNotTaken, which aimstat never reads, as the enemy was out
// of view before too, more than aimViewHalf away. Random enemies and walls, and the edges:
// the eye on an aim point, aim points at the same angle, NaN, the aim straight at a point and straight away.
// Catches: an angle that differs in any bit (a point left out that was the nearest, the zero-length or NaN rule lost), an enemy
// in view or hidden otherwise than before (a map hit at the enemy's radius, an object nearer than the map's wall).
func TestAimSeesAsBefore(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(7))
	walls := func(n int) *collision.World {
		var tris []collision.Triangle9
		for range n {
			c := Vec{rng.Float64()*60 - 30, rng.Float64() * 6, rng.Float64()*60 - 30}
			var tri collision.Triangle9
			for k := range 3 {
				for j := range 3 {
					tri[3*k+j] = c[j] + rng.Float64()*8 - 4
				}
			}
			tris = append(tris, tri)
		}
		return collision.NewWorld(tris, nil, nil, "walls", nil)
	}
	c := &Combat{}
	unit := func() Vec { return vec.Normalize(Vec{rng.NormFloat64(), rng.NormFloat64(), rng.NormFloat64()}) }
	target := func() Target {
		t := Target{Entity: uint32(rng.Intn(100)), Feet: Vec{rng.Float64()*60 - 30, rng.Float64() * 4, rng.Float64()*60 - 30},
			Height: 1 + rng.Float64(), Radius: rng.Float64() * 0.6, Eye: 0.5 + rng.Float64(), Yaw: rng.Float64() * 7}
		if rng.Intn(4) == 0 {
			q := unit()
			w := rng.Float64()
			t.Turn = [4]float64{q[0], q[1], q[2], w}
			if rng.Intn(2) == 0 { // a unit rotation, as the bodies' are
				n := math.Sqrt(1 + w*w)
				t.Turn = [4]float64{q[0] / n, q[1] / n, q[2] / n, w / n}
			}
		}
		for range rng.Intn(18) {
			v := Volume{A: Vec{rng.Float64() - 0.5, rng.Float64() * 2, rng.Float64() - 0.5}, Radius: 0.2}
			v.B = v.A
			if rng.Intn(3) > 0 {
				v.B = Vec{rng.Float64() - 0.5, rng.Float64() * 2, rng.Float64() - 0.5}
			}
			if rng.Intn(8) == 0 {
				v.Planes = [][4]float64{{0, 1, 0, 1}}
			}
			t.Volumes = append(t.Volumes, v)
			if rng.Intn(6) == 0 { // the same aim point again
				t.Volumes = append(t.Volumes, v)
			}
		}
		return t
	}
	notTaken := 0
	same := func(i int, a, b aimstat.Seen, why string) {
		offset := math.Float32bits(a.Offset) == math.Float32bits(b.Offset)
		if !offset && b.Offset == aimNotTaken && float64(a.Offset) >= aimViewHalf && !a.InView && !a.On {
			offset = true
			notTaken++
		}
		if a.ID != b.ID || !offset || a.InView != b.InView || a.On != b.On {
			t.Fatalf("case %d (%s): %+v before, %+v now", i, why, a, b)
		}
	}
	// a wall of the map exactly at the enemy's radius short of him leaves him in view (wall >= length - radius), and one a hair
	// nearer hides him
	enemy := Target{Feet: Vec{0, 0, 20}, Height: 2, Radius: 0.5, Eye: 1.6}
	for _, z := range []float64{19.5, math.Nextafter(19.5, 0)} {
		wall := collision.NewWorld([]collision.Triangle9{{-5, -5, z, 5, -5, z, 0, 5, z}}, nil, nil, "wall", nil)
		if d, _ := RayWorldIn(wall, Vec{0, 1, 0}, Vec{0, 0, 1}, 20, collision.Shots); d != z {
			t.Fatalf("the wall at %v is met at %v", z, d)
		}
		before := c.aimSeeBefore(&enemy, Vec{0, 1, 0}, Aim(0, 0), 0, wall)
		same(-1, before, c.aimSee(nil, &enemy, Vec{0, 1, 0}, Aim(0, 0), 0, wall, wall.WithOverlay(nil), new(collision.Wall)), "a wall at the radius")
		if before.InView != (z == 19.5) {
			t.Fatalf("a wall at %v: in view %v", z, before.InView)
		}
	}
	inView, byMap, byObjects := 0, 0, 0
	var last collision.Wall // kept from case to case, over other enemies and other maps
	for i := range 4000 {
		world := walls(rng.Intn(80))
		if rng.Intn(2) == 0 {
			world = world.WithOverlay(overlayOf{walls(rng.Intn(20))})
		}
		for range 10 {
			tg := target()
			eye := Vec{rng.Float64()*60 - 30, rng.Float64() * 4, rng.Float64()*60 - 30}
			aim := unit()
			switch rng.Intn(8) {
			case 0: // straight at an aim point, or straight away from it
				mid, _ := aimToward(&tg, eye)
				aim = mid
				if rng.Intn(2) == 0 {
					aim = Vec{-mid[0], -mid[1], -mid[2]}
				}
			case 1: // the eye on the head, or within a hair of it
				eye = Vec{tg.Feet[0], tg.Feet[1] + tg.Eye - 0.1, tg.Feet[2] + float64(rng.Intn(2))*1e-7}
			case 2: // a NaN in the body
				tg.Volumes = append(tg.Volumes, Volume{A: Vec{math.NaN(), 0, 0}})
			}
			if o := aimOffset(&tg, eye, aim); math.Float64bits(o) != math.Float64bits(aimOffsetBefore(&tg, eye, aim)) && !(math.IsNaN(o) && math.IsNaN(aimOffsetBefore(&tg, eye, aim))) {
				t.Fatalf("case %d: offset %v, before %v", i, o, aimOffsetBefore(&tg, eye, aim))
			}
			before := c.aimSeeBefore(&tg, eye, aim, 0, world)
			same(i, before, c.aimSee(nil, &tg, eye, aim, 0, world, world.WithOverlay(nil), &last), "map and objects")
			same(i, before, c.aimSee(nil, &tg, eye, aim, 0, world, world.WithOverlay(nil), &last), "the wall found just before")
			same(i, c.aimSeeBefore(&tg, eye, aim, 0, nil), c.aimSee(nil, &tg, eye, aim, 0, nil, nil, new(collision.Wall)), "no collision")
			toward, length := aimToward(&tg, eye)
			wall, hit := RayWorldIn(world.WithOverlay(nil), eye, toward, length, collision.Shots)
			switch {
			case aimOffsetBefore(&tg, eye, aim) >= aimViewHalf || length == 0:
			case before.InView:
				inView++
			case hit && wall < length-tg.Radius:
				byMap++
			default:
				byObjects++
			}
		}
	}
	t.Logf("of 40000: %d in view, %d hidden by the map, %d by the objects; %d answers with no angle taken", inView, byMap, byObjects, notTaken)
	if inView < 1000 || byMap < 1000 || byObjects < 1000 || notTaken < 10000 {
		t.Fatal("the cases do not try every answer")
	}
}

func BenchmarkAimSee(b *testing.B) {
	c := &Combat{}
	eye := Vec{0, 1.6, 0}
	aim := Aim(100, 0)
	var enemies [11]Target
	for i := range enemies {
		enemies[i] = Target{Entity: uint32(i + 1), Feet: Vec{float64(i*3 - 15), 0, 25}, Height: 1.8, Radius: 0.4, Eye: 1.6}
	}
	var walls [11]collision.Wall
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		for j := range enemies {
			c.aimSee(nil, &enemies[j], eye, aim, 0, wallWorld{z: 100}, nil, &walls[j])
		}
	}
}

// BenchmarkAimSeeAround is a command's aim against enemies all around the player, as in a fight: the ones off to the side and
// behind take no angle and no ray (aimBeyond), each with a dozen hit volumes; walls of the map and of the objects.
func BenchmarkAimSeeAround(b *testing.B) {
	c := &Combat{}
	eye := Vec{0, 1.6, 0}
	var tris []collision.Triangle9
	for i := range 40 {
		a := float64(i) * 0.7
		x, z := 12*math.Cos(a), 12*math.Sin(a)
		tris = append(tris, collision.Triangle9{x - 2, 0, z, x + 2, 0, z, x, 4, z + 1})
	}
	world := collision.NewWorld(tris, nil, nil, "walls", nil)
	objects := collision.NewWorld(tris[:8], nil, nil, "objects", nil)
	full := world.WithOverlay(overlayOf{objects})
	mapOnly := full.WithOverlay(nil)
	var enemies [11]Target
	var walls [11]collision.Wall
	for i := range enemies {
		a := float64(i) * 2 * math.Pi / 11
		e := Target{Entity: uint32(i + 1), Feet: Vec{20 * math.Sin(a), 0, 20 * math.Cos(a)}, Height: 1.8, Radius: 0.4, Eye: 1.6, Yaw: a}
		for k := range 12 {
			y := 0.15 * float64(k)
			e.Volumes = append(e.Volumes, Volume{A: Vec{-0.2, y, 0}, B: Vec{0.2, y + 0.1, 0}, Radius: 0.15})
		}
		enemies[i] = e
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		aim := Aim((i*977)%65536, 0)
		for j := range enemies {
			c.aimSee(nil, &enemies[j], eye, aim, 0, full, mapOnly, &walls[j])
		}
	}
}
