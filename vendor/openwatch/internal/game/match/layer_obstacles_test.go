// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"math/rand"
	"testing"

	"openwatch/internal/game/contacts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/graph"
)

func TestAnAnimatedObstacleReusesItsNodeMesh(t *testing.T) {
	identity := props.Quat{0, 0, 0, 1}
	local := props.Shape{
		Kind: props.Mesh, Node: 1,
		Vertices: []props.Vec{{0, 0, 0}, {1, 0, 0}, {0, 1, 0}},
		Records:  []props.Record{{A: 0, B: 1, C: 2, W0: -1, W1: -1, W2: -1, Mask: 1}},
	}
	base := props.Shape{Kind: props.Sphere, Radius: 1, Mask: 1}
	s := solid{
		object: mapobjs.Object{Scale: [3]float64{1, 1, 1}},
		shapes: []props.Shape{local, base},
		local:  []props.Shape{local, base},
		posed:  map[uint32]props.Frame{1: {T: props.Vec{1, 0, 0}, Q: identity}},
	}
	at := [3]float64{10, 0, 0}
	first := s.obstaclesAt(at, identity, 2, 0)
	s.posed[1] = props.Frame{T: props.Vec{3, 0, 0}, Q: identity}
	s.geoms = nil // an animation pose invalidates geometry in the object's frame
	second := s.obstaclesAt(at, identity, 2, 0)
	before, after := first[0].Shape, second[0].Shape
	if before.Geometry != after.Geometry || s.geoms[0] != nil {
		t.Fatal("the animated node should reuse its local mesh without building another tree in the object's frame")
	}
	if before.Frame.T != (contacts.V3{11, 0, 0}) || after.Frame.T != (contacts.V3{13, 0, 0}) {
		t.Fatalf("mesh frames = %v, %v, want x = 11, 13", before.Frame.T, after.Frame.T)
	}
	fixed := second[1].Shape
	if fixed.Frame.T != (contacts.V3{10, 0, 0}) || fixed.Order != after.Order+1 {
		t.Fatalf("base shape frame or order changed: %v, %d", fixed.Frame.T, fixed.Order)
	}
}

func TestSolidObstaclesKeepTheirShapeOrderAndNodeTurns(t *testing.T) {
	identity := props.Quat{0, 0, 0, 1}
	rotation := props.Quat{0, 0.6, 0, 0.8}
	boneTurn := props.Quat{0.25, 0, 0, 0.97}
	shapes := []props.Shape{
		{Kind: props.Sphere, Radius: 1, Mask: 1, Node: 1},
		{Kind: props.Sphere, Radius: 2, Mask: 1, Node: 1},
		{Kind: props.Sphere, Radius: 1, Mask: 1, Node: 2},
		{Kind: props.Sphere, Radius: 1, Mask: 1, Node: 3},
		{Kind: props.Sphere, Radius: 1, Mask: 1},
	}
	local := append([]props.Shape(nil), shapes...)
	local[2].Node = 4 // The shape uses the object frame and keeps its node's body turn.
	s := solid{
		object:  mapobjs.Object{Placeable: 42, Scale: [3]float64{1, 1, 1}, Rotation: [4]float64{0, 0, 0, 1}},
		carries: true,
		shapes:  shapes,
		local:   local,
		posed: map[uint32]props.Frame{
			1: {T: props.Vec{0, 2, 0}, Q: boneTurn},
			2: {T: props.Vec{0, 3, 0}, Q: boneTurn},
			3: {T: props.Vec{0, 4, 0}, Q: identity},
		},
	}
	at := [3]float64{10, 0, 0}
	const number = 2
	s.buildAt(at, rotation, number)
	worldTurn := contacts.Quat(mulQuat(rotation, boneTurn))
	wantFrames := []contacts.Body{
		{T: contacts.V3{10, 2, 0}, Q: contacts.BodyTurn(worldTurn)},
		{T: contacts.V3{10, 2, 0}, Q: contacts.BodyTurn(worldTurn)},
		{T: contacts.V3{10, 0, 0}, Q: contacts.BodyTurn(contacts.Quat(rotation))},
		{T: contacts.V3{10, 4, 0}, Q: contacts.BodyTurn(contacts.Quat(rotation))},
		{T: contacts.V3{10, 0, 0}, Q: contacts.BodyTurn(contacts.Quat(rotation))},
	}
	for i, o := range s.obstacles {
		shape := o.Shape
		if shape.Order != 1<<29+number*16+i || shape.Node != shapes[i].Node || shape.Owner != s.object.Entity() || !shape.Dynamic {
			t.Errorf("shape %d has order %d, node %d, owner %x, dynamic %v", i, shape.Order, shape.Node, shape.Owner, shape.Dynamic)
		}
		if *shape.Frame != wantFrames[i] {
			t.Errorf("shape %d frame = %v, want %v", i, *shape.Frame, wantFrames[i])
		}
		if i < 3 {
			if shape.Body == nil || *shape.Body != worldTurn {
				t.Errorf("shape %d body turn = %v, want %v", i, shape.Body, worldTurn)
			}
		} else if shape.Body != nil {
			t.Errorf("shape %d body turn = %v, want nil", i, *shape.Body)
		}
	}
	old := s.obstacles[0].Shape
	s.buildAt(at, rotation, number)
	if shape := s.obstacles[0].Shape; shape == old || shape.Frame == old.Frame || shape.Body == old.Body {
		t.Fatal("a rebuild must leave the previous contact shape and its frame untouched")
	}
	s.carries = false
	step := s.stepShapes(number)
	move := s.moveObstacles(number)
	for i := range shapes {
		if step[i].Owner != 0 || step[i].Node != shapes[i].Node || move[i].Shape.Owner != 0 || move[i].Shape.Node != shapes[i].Node {
			t.Errorf("shape %d stepped or move metadata changed", i)
		}
	}
}

// A move's scan leaves a carrier out of its reach unbuilt (Match.scannedNear). It must take the obstacles a scan that builds every
// carrier takes, where that one has them, and whoever reads the box afterwards must read the one of the last pose (settle).
func TestAScanThatLeavesFarCarriersUnbuiltTakesTheSameObstacles(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs":[],"definitions":{"0x0400000000000516":{"flags":"","idleClip":{"clip":"0x0A00000000002A93",
		"seconds":2,"fps":30,"samples":{"1":[[0,0,0],[9,3,0],[24,2,-20]]},"rotations":{"1":[[0,0,0,1],[0,0.6,0,0.8],[0.6,0,0,0.8]]}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	clip, _ := store.IdleClipOf(0x0400000000000516)
	r := rand.New(rand.NewSource(5))
	mesh := func(node uint32) props.Shape {
		v := func() props.Vec { return props.Vec{r.Float32()*8 - 4, r.Float32()*2 - 1, r.Float32()*8 - 4} }
		return props.Shape{Kind: props.Mesh, Node: node, Vertices: []props.Vec{v(), v(), v()},
			Records: []props.Record{{A: 0, B: 1, C: 2, W0: -1, W1: -1, W2: -1, Mask: 1}}}
	}
	lazy, built := &Match{}, &Match{}
	for i := range 12 {
		shapes := []props.Shape{mesh(1), mesh(0), {Kind: props.Sphere, Centre: props.Vec{0, 2, 0}, Radius: 1, Mask: 1, Node: 1}}
		scale := 0.5 + r.Float64()
		turn := r.Float64() * math.Pi
		for _, m := range []*Match{lazy, built} {
			s := solid{carries: true, shapes: shapes, local: shapes, object: mapobjs.Object{Placeable: i + 1, Definition: 0x0400000000000516,
				Scale: [3]float64{scale, scale, scale}}, idle: &idleLoop{clip: clip, library: framesOfPoses{}, rate: 1, start: float64(i) / 7}}
			s.buildAt([3]float64{float64(i%4) * 15, float64(i % 3), float64(i/4) * 15}, props.Quat{0, float32(math.Sin(turn / 2)), 0, float32(math.Cos(turn / 2))}, i)
			m.solids = append(m.solids, s)
		}
	}
	taken, waited := 0, 0
	for range 4000 {
		tick, lag := 100+r.Intn(40), float64(r.Intn(4))*0.016
		at, reach := [3]float64{r.Float64()*130 - 45, r.Float64()*10 - 3, r.Float64()*115 - 45}, r.Float64()*3
		for _, m := range []*Match{lazy, built} {
			m.tick, m.viewLag = tick, lag
		}
		for i := range built.solids {
			built.refresh(&built.solids[i], i)
		}
		got, want := lazy.solidsFor(at, reach, 0), built.solidsFor(at, reach, 0)
		if len(got) != len(want) {
			t.Fatalf("at %v, reach %g: %d obstacles, want %d", at, reach, len(got), len(want))
		}
		for k := range want {
			g, w := got[k].Shape, want[k].Shape
			if g.Order != w.Order || g.FatLow != w.FatLow || g.FatHigh != w.FatHigh || *g.Frame != *w.Frame {
				t.Fatalf("at %v, reach %g: obstacle %d is %d at %v, want %d at %v", at, reach, k, g.Order, g.Frame.T, w.Order, w.Frame.T)
			}
		}
		taken += len(want)
		n := r.Intn(len(lazy.solids))
		if lazy.solids[n].unbuilt {
			waited++
		}
		entity := lazy.solids[n].object.Entity()
		if g, w := lazy.insideSolid(entity, at), built.insideSolid(entity, at); g != w || lazy.solids[n].low != built.solids[n].low {
			t.Fatalf("solid %d: inside %v with its box at %v, want %v at %v", n, g, lazy.solids[n].low, w, built.solids[n].low)
		}
	}
	if taken == 0 || waited < 1000 {
		t.Fatalf("the scans do not try both: %d obstacles taken, %d carriers left unbuilt", taken, waited)
	}
	t.Logf("%d obstacles taken, %d of 4000 carriers looked at were unbuilt", taken, waited)
}

func BenchmarkRebuildIdleSolidObstacles(b *testing.B) {
	for _, bench := range []struct {
		name   string
		framed int
	}{{"one", 1}, {"shared", 6}} {
		b.Run(bench.name, func(b *testing.B) {
			s := solid{
				object:  mapobjs.Object{Scale: [3]float64{1, 1, 1}},
				carries: true,
				idle:    &idleLoop{},
				posed:   map[uint32]props.Frame{1: {T: props.Vec{0, 2, 0}, Q: props.Quat{0.25, 0, 0, 0.97}}},
			}
			for i := 0; i < bench.framed; i++ {
				s.shapes = append(s.shapes, props.Shape{Kind: props.Sphere, Radius: 1, Mask: 1, Node: 1})
			}
			s.shapes = append(s.shapes, props.Shape{Kind: props.Sphere, Radius: 1, Mask: 1})
			s.local = s.shapes
			at, rotation := [3]float64{10, 0, 0}, props.Quat{0, 0.6, 0, 0.8}
			for b.Loop() {
				s.buildAt(at, rotation, 1)
			}
		})
	}
}

// Catches: the ground probe standing a body on the back of a map object's mesh face. Hanamura's object 0x800002C9 (definition
// 0x428, model 0xD41 at scale 0.8) is a mesh closed underneath: its bottom faces lie 1.294 m up with their normals down, over the
// floor at y 1.0. A body put inside it stood on the back of a bottom face at 1.294 on the server, where the client's own probe
// passes that face and stands on the floor at 1.000 (run 20261206-142330-bc_obj428: 160 rows while it stood there; the client
// stopped at the object's side, x -6.413, as the server did, so the object is solid on both).
func TestAGroundProbeMeetsNoBackOfAnObjectFace(t *testing.T) {
	a, p := modeMatch(t, guidname.MapHanamura, guidname.ModeAssault, "Assault", nil)
	if err := a.m.Teleport(p, [3]float64{-4.26, 1.3, 0.58}); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 1)
	if y := p.mover.Position[1]; math.Abs(y-1.0) > 0.01 {
		t.Errorf("the body inside the object stands at y %.3f, want the floor's 1.000 (1.294 is the back of the object's bottom face)", y)
	}
}

// Catches: the ground probe standing a body on a carrier's top whose faces turn down. Hanamura's carrier of definition 0x3B6 at
// (66.29, -10.75) has a movement mesh (mask 0x19A) whose top at y -1.44 is wound with its normals down. The client's body passes
// it and stands at -1.709, unparented, where a two-sided probe stood it on the top, parented to the carrier (main 1b1005ccc, run
// 20261206-173026-hn_3b6: 391 move_mismatch rows, client y -1.709 against the carrier's top).
func TestAGroundProbePassesACarriersDownFacingTop(t *testing.T) {
	a, p := modeMatch(t, guidname.MapHanamura, guidname.ModeAssault, "Assault", nil)
	if err := a.m.Teleport(p, [3]float64{66.29, -1.14, -10.75}); err != nil {
		t.Fatal(err)
	}
	a.play(p, 0, 1)
	if y := p.mover.Position[1]; math.Abs(y+1.709) > 0.01 {
		t.Errorf("the body stands at y %.3f, want the client's -1.709 (-1.44 is the back of the carrier's top)", y)
	}
}
