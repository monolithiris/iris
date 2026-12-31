// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import (
	"encoding/json"
	"os"
	"testing"
)

// Slice pr7 of the client contact solver port: convex.go contacts (CapsuleHull, CapsuleCapsule, CapsuleSphere,
// ConvexManifold), contact.go (MeshContact, ConvexContact) and body.go (Move, setPosition, Fits) through move
// sequences on the Practice Range piece of meshCases. Appended after the pr6 cases, so those stay the same.

// boxHull is a box polytope with its half edges (twins side by side), faces wound counter-clockwise from outside.
func boxHull(centre, half V3) *Hull {
	h := &Hull{Centroid: centre, Mask: 0xFFFF}
	for b := 0; b < 8; b++ {
		h.Vertices = append(h.Vertices, add(centre, V3{half[0] * float32(b&1*2-1), half[1] * float32(b>>1&1*2-1), half[2] * float32(b>>2&1*2-1)}))
	}
	loops := [6][4]int{{0, 4, 6, 2}, {1, 3, 7, 5}, {0, 1, 5, 4}, {2, 6, 7, 3}, {0, 2, 3, 1}, {4, 5, 7, 6}}
	normals := [6]V3{{-1, 0, 0}, {1, 0, 0}, {0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}}
	type key struct{ a, b int }
	index := map[key]int{}
	h.Edges = make([]HalfEdge, 24)
	next := 0
	for f, loop := range loops {
		ids := [4]int{}
		for k := 0; k < 4; k++ {
			a, b := loop[k], loop[(k+1)%4]
			if j, ok := index[key{b, a}]; ok {
				ids[k] = j + 1
			} else {
				ids[k] = next
				index[key{a, b}] = next
				next += 2
			}
			h.Edges[ids[k]].Origin, h.Edges[ids[k]].Face = a, f
		}
		for k := 0; k < 4; k++ {
			h.Edges[ids[k]].Next = ids[(k+1)%4]
		}
		h.Faces = append(h.Faces, ids[0])
		n := normals[f]
		h.Planes = append(h.Planes, [4]float32{n[0], n[1], n[2], dot(n, h.Vertices[loop[0]])})
	}
	for k := range h.Edges {
		h.Edges[k].Twin = 1 - 2*(k&1)
	}
	return h
}

func (l *flat) hull(h *Hull) {
	l.v(h.Centroid)
	l.vs(h.Vertices)
	l.i(len(h.Planes))
	for _, p := range h.Planes {
		l.f(p[0])
		l.f(p[1])
		l.f(p[2])
		l.f(p[3])
	}
	l.i(len(h.Faces))
	for _, f := range h.Faces {
		l.i(f)
	}
	l.i(len(h.Edges))
	for _, e := range h.Edges {
		l.i(e.Twin)
		l.i(e.Origin)
		l.i(e.Face)
		l.i(e.Next)
	}
}

func (g *goldenGen) slice7Cases() {
	for n := 0; n < 400; n++ {
		h := boxHull(g.vec(0.5), V3{abs32(g.s(0.1, 1)), abs32(g.s(0.1, 1)), abs32(g.s(0.1, 1))})
		radius := g.s(0.1, 0.6)
		p0 := add(h.Centroid, g.vec(1.5))
		dir := g.vec(1)
		if n%4 == 0 {
			dir = V3{0, 1, 0} // upright, as the character's
		}
		p1 := add(p0, dir)
		if n%7 == 0 {
			p1 = p0 // a sphere
		}
		cache := NoCache
		var in, out flat
		in.hull(h)
		in.v(p0)
		in.v(p1)
		in.f(radius)
		for k := 0; k < 2; k++ { // twice: the second call starts from the first's cache
			m, c := CapsuleHull(h, p0, p1, radius, cache)
			out.manifold(m)
			out.cache(c)
			cache = c
		}
		g.add("capsule_hull", "rand", in, out)

		a0, b0 := g.vec(1), g.vec(1)
		a1, b1 := add(a0, g.vec(1)), add(b0, g.vec(1))
		switch n % 5 {
		case 0: // nearly parallel
			d := g.vec(1)
			a1, b1 = add(a0, d), add(b0, add(scale(d, g.s(0.5, 1.5)), g.vec(0.01)))
		case 1:
			a1 = a0
		case 2:
			b1 = b0
		}
		ra, rb := g.s(0.05, 0.8), g.s(0.05, 0.8)
		in, out = nil, nil
		in.v(a0)
		in.v(a1)
		in.f(ra)
		in.v(b0)
		in.v(b1)
		in.f(rb)
		out.manifold(CapsuleCapsule(a0, a1, ra, b0, b1, rb))
		out.manifold(CapsuleSphere(a0, a1, ra, b0, rb))
		g.add("capsule_pair", "rand", in, out)

		// ConvexManifold: a turned box against a capsule, a capsule against a capsule and a sphere
		fa, fb := Body{T: g.vec(1), Q: g.quat()}, Body{T: g.vec(1), Q: Identity}
		cap := &Capsule{A: V3{0, radius, 0}, B: V3{0, radius + g.s(0, 1.5), 0}, Radius: radius}
		in, out = nil, nil
		in.hull(h)
		in.v(fa.T)
		in.q(fa.Q)
		in.v(fb.T)
		in.v(cap.A)
		in.v(cap.B)
		in.f(cap.Radius)
		in.v(a0)
		in.v(a1)
		in.f(ra)
		m, c := ConvexManifold(h, fa, cap, fb, NoCache)
		out.manifold(m)
		out.cache(c)
		m, _ = ConvexManifold(cap, fb, &Capsule{A: a0, B: a1, Radius: ra}, fa, NoCache)
		out.manifold(m)
		m, _ = ConvexManifold(cap, fb, &Sphere{Centre: a0, Radius: ra}, fa, NoCache)
		out.manifold(m)
		g.add("convex_manifold", "rand", in, out)
	}
}

func (l *flat) moveResult(r MoveResult, b *CharacterBody) {
	l.v(r.Position)
	l.b(r.Touching)
	l.i(len(r.Planes))
	for _, p := range r.Planes {
		l.v(p.Normal)
		l.f(p.Offset)
		l.b(p.Dynamic)
		l.b(p.Character)
	}
	l.i(b.Budget)
}

// bodyCases: a world of the meshCases map and prop plus box hulls (some turned), capsules and spheres along the walk,
// and move sequences of bodies of three sizes through it (falls, walks into the shapes, steps up), with Fits checks
// and other characters put in by SetObstacles.
func (g *goldenGen) bodyCases(t *testing.T, path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var mg mapGolden
	if err := json.Unmarshal(raw, &mg); err != nil {
		t.Fatal(err)
	}
	ticks := mg.Scenarios[0].Ticks
	tickPos := func(k int) V3 { p := ticks[k].Pos; return V3Of(p[0], p[1], p[2]) }
	shapes := append([]*StaticShape{}, g.base...)
	var in flat
	for k := 0; k < 18; k++ {
		at := add(tickPos(g.r.Intn(len(ticks))), V3{g.s(-1.5, 1.5), g.s(-0.3, 0.6), g.s(-1.5, 1.5)})
		var fr *Body
		if k%4 == 0 {
			fr = &Body{T: at, Q: g.quat()}
			at = V3{}
		}
		var geo Geometry
		kind := k % 3
		switch kind {
		case 0:
			geo = boxHull(at, V3{g.s(0.1, 0.8), g.s(0.05, 0.6), g.s(0.1, 0.8)})
		case 1:
			geo = &Capsule{A: add(at, V3{0, 0.3, 0}), B: add(at, V3{g.s(-0.5, 0.5), 1.5, 0}), Radius: g.s(0.2, 0.5), Mask: 0xFFFF}
		case 2:
			geo = &Sphere{Centre: add(at, V3{0, 0.5, 0}), Radius: g.s(0.2, 0.8), Mask: 0xFFFF}
		}
		in.i(kind)
		switch q := geo.(type) {
		case *Hull:
			in.hull(q)
		case *Capsule:
			in.v(q.A)
			in.v(q.B)
			in.f(q.Radius)
		case *Sphere:
			in.v(q.Centre)
			in.f(q.Radius)
		}
		in.b(fr != nil)
		if fr != nil {
			in.v(fr.T)
			in.q(fr.Q)
		}
		shapes = append(shapes, NewStaticShape(geo, fr, 2+k))
	}
	world := NewStaticWorld(shapes)
	g.add("body_world", "map", in, flat{})

	sizes := [][2]float32{{0.4, 1.4}, {0.3, 1.0}, {0.55, 1.1}}
	cats := []int{0x10, 0x8, 0x18}
	for n := 0; n < 60; n++ {
		size := sizes[n%3]
		cat := cats[n%3]
		k0 := g.r.Intn(len(ticks))
		start := add(tickPos(k0), V3{g.s(-1, 1), g.s(0, 0.4), g.s(-1, 1)})
		b := NewCharacterBody(size[0], size[1], world, cat)
		b.Teleport(start)
		in, out := flat{}, flat{}
		in.v(start)
		in.f(size[0])
		in.f(size[1])
		in.i(cat)
		steps := 40
		in.i(steps)
		dt := 1.0 / 62.5
		heading := g.vec(1)
		heading[1] = 0
		for s := 0; s < steps; s++ {
			if s == 10 && n%4 == 1 { // another character in the way (friendly half the time)
				o := Obstacle{A: add(b.Position(), V3{0.6, 0.35, 0}), B: add(b.Position(), V3{0.6, 1.4, 0}), Radius: 0.35, Mask: 0xFFFF, Friendly: n%8 == 1}
				b.SetObstacles([]Obstacle{o})
				in.i(1)
				in.v(o.A)
				in.v(o.B)
				in.f(o.Radius)
				in.b(o.Friendly)
			} else if s == 30 && n%4 == 1 {
				b.SetObstacles(nil)
				in.i(2)
			} else {
				in.i(0)
			}
			speed := g.s(2, 9)
			disp := V3{heading[0] * speed * float32(dt), g.s(-12, 3) * float32(dt), heading[2] * speed * float32(dt)}
			if s%13 == 12 {
				heading = g.vec(1)
				heading[1] = 0
			}
			adaptive := n%2 == 0
			in.v(disp)
			in.b(adaptive)
			r := b.Move(disp, dt, 20, adaptive)
			out.moveResult(r, b)
			out.b(b.Fits(size[0], size[1]+0.5))
			out.b(b.Fits(size[0]*0.8, size[1]*0.7))
		}
		g.add("body_move", "map", in, out)
	}
}

func TestDumpContactsGoldenSlice7Hull(t *testing.T) {
	h := boxHull(V3{1, 2, 3}, V3{0.5, 0.25, 1})
	for f := range h.Planes {
		e := h.Faces[f]
		for k := 0; k < 4; k++ {
			if h.Edges[e].Face != f || h.Edges[e+h.Edges[e].Twin].Origin == h.Edges[e].Origin {
				t.Fatalf("face %d edge %d", f, e)
			}
			e = h.Edges[e].Next
		}
		if e != h.Faces[f] {
			t.Fatalf("face %d loop", f)
		}
	}
	if h.findEdge(0, 1) < 0 || h.findEdge(1, 0) < 0 {
		t.Fatal("findEdge")
	}
}
