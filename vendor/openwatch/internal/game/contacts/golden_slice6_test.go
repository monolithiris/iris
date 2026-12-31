// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import (
	"encoding/json"
	"os"
	"testing"
)

// Slice pr6 of the client contact solver port: cluster.go (ReducePoints, ClusterManifolds), box.go (TriangleBox,
// NewBoxConstants) and clip.go (ClipVelocity). Appended to TestDumpContactsGolden after the pr5 cases, so the pr5
// cases stay the same.

func (l *flat) point(p Point) {
	l.v(p.Position)
	l.f(p.Separation)
	for _, x := range p.ID {
		l.i(x)
	}
}

func (g *goldenGen) unit() V3 {
	for {
		v := g.vec(1)
		if d := dot(v, v); d > 0.01 && d < 1 {
			return normalize(v)
		}
	}
}

func (g *goldenGen) points(n int, centre V3, m float64) []Point {
	out := make([]Point, n)
	for k := range out {
		out[k] = Point{Position: add(centre, g.vec(m)), Separation: g.s(-0.05, 0.05), ID: FeatureID{g.r.Intn(3), g.r.Intn(50), g.r.Intn(3), -1, 0}}
	}
	return out
}

func (g *goldenGen) slice6Cases() {
	for n := 0; n < 300; n++ {
		// ReducePoints: clusters of 1..12 points, tight (under the 2 cm spread) or wide; some collinear
		normal := g.unit()
		if n%6 == 0 {
			normal = V3{0, 1, 0}
		}
		m := 0.5
		if n%5 == 0 {
			m = 0.005
		}
		pts := g.points(1+g.r.Intn(12), g.vec(5), m)
		if n%9 == 0 {
			for k := range pts {
				pts[k].Position = add(pts[0].Position, scale(V3{1, 0.5, 0}, float32(k)*0.1))
			}
		}
		var in, out flat
		in.v(normal)
		in.i(len(pts))
		for _, p := range pts {
			in.point(p)
		}
		red := ReducePoints(normal, pts)
		out.i(len(red))
		for _, p := range red {
			out.point(p)
		}
		g.add("reduce_points", "rand", in, out)

		// ClusterManifolds: 1..8 manifolds with normals around 1..4 directions (some within 5 degrees)
		dirs := make([]V3, 1+g.r.Intn(4))
		for k := range dirs {
			dirs[k] = g.unit()
		}
		ms := make([]Manifold, 1+g.r.Intn(8))
		in, out = nil, nil
		in.i(len(ms))
		for k := range ms {
			nrm := normalize(add(dirs[g.r.Intn(len(dirs))], g.vec(0.06)))
			ms[k] = Manifold{Normal: nrm, Points: g.points(g.r.Intn(4), g.vec(2), 0.4)}
			in.v(nrm)
			in.i(len(ms[k].Points))
			for _, p := range ms[k].Points {
				in.point(p)
			}
		}
		for _, c := range ClusterManifolds(ms) {
			out.manifold(c)
		}
		g.add("cluster_manifolds", "rand", in, out)

		// TriangleBox: a triangle and a box around a point near it (float64 corners, unrounded)
		v0, v1, v2 := g.vec(3), g.vec(3), g.vec(3)
		if n%8 == 0 {
			v2 = add(v0, scale(sub(v1, v0), 0.5)) // degenerate
		}
		c := add(scale(add(add(v0, v1), v2), float32(1.0/3)), g.vec(2))
		h := [3]float64{g.r.Float64() * 1.5, g.r.Float64() * 1.5, g.r.Float64() * 1.5}
		var lo, hi [3]float64
		for k := 0; k < 3; k++ {
			lo[k] = float64(c[k]) - h[k] + g.r.Float64()*1e-4
			hi[k] = float64(c[k]) + h[k]
		}
		in, out = nil, nil
		in.v(v0)
		in.v(v1)
		in.v(v2)
		for k := 0; k < 3; k++ {
			in.d(lo[k])
			in.d(hi[k])
		}
		bc := NewBoxConstants(v0, v1, v2)
		out.v(bc.n)
		out.v(bc.absN)
		for _, e := range bc.edges {
			out.v(e.u)
			out.v(e.spanHalf)
			out.v(e.uz)
			out.v(e.uy)
		}
		out.b(TriangleBox(v0, v1, v2, lo, hi, nil))
		out.b(TriangleBox(v0, v1, v2, lo, hi, bc))
		g.add("triangle_box", "rand", in, out)

		// ClipVelocity: 0..10 planes (over 8: the QP), some facing the velocity, some parallel pairs
		v := g.vec(8)
		if n%11 == 0 {
			v = V3{}
		}
		planes := make([]Plane, g.r.Intn(11))
		in, out = nil, nil
		in.v(v)
		in.i(len(planes))
		for k := range planes {
			nrm := g.unit()
			if k > 0 && n%4 == 0 {
				nrm = normalize(add(planes[k-1].Normal, g.vec(0.02)))
			}
			if n%3 == 0 && k == 0 && dot(v, v) > 0 {
				nrm = scale(normalize(v), -1)
			}
			planes[k] = Plane{Normal: nrm, Offset: g.s(-0.1, 0.1)}
			in.v(nrm)
			in.f(planes[k].Offset)
		}
		out.v(ClipVelocity(v, planes))
		g.add("clip_velocity", "rand", in, out)
	}
}

type meshGolden struct {
	Scenarios []struct {
		Triangles [][9]float64 `json:"triangles"`
		Masks     []int        `json:"masks"`
		Surfaces  []int        `json:"surfaces"`
		Ticks     []struct {
			Pos [3]float64 `json:"pos"`
			Vel [3]float64 `json:"vel"`
		} `json:"ticks"`
	} `json:"scenarios"`
}

// buildMesh is the map piece as a MeshShape: shared vertices (exact corner bits), wings from the shared edges.
func buildMesh(tris [][3]V3, masks, surfaces []int, raw bool, sc V3) ([]V3, []MeshRecord) {
	index := map[V3]int32{}
	var verts []V3
	vid := func(p V3) int32 {
		if i, ok := index[p]; ok {
			return i
		}
		index[p] = int32(len(verts))
		verts = append(verts, p)
		return index[p]
	}
	type edge struct{ a, b int32 }
	recs := make([]MeshRecord, len(tris))
	owner := map[edge]int{}
	for i, c := range tris {
		a, b, cc := vid(c[0]), vid(c[1]), vid(c[2])
		recs[i] = MeshRecord{A: a, B: b, C: cc, W0: -1, W1: -1, W2: -1, Mask: uint16(masks[i]), Surface: uint16(surfaces[i])}
		for _, e := range []edge{{a, b}, {b, cc}, {cc, a}} {
			owner[e] = i
		}
	}
	for i := range recs {
		r := &recs[i]
		corners := [3]int32{r.A, r.B, r.C}
		ws := [3]*int32{&r.W0, &r.W1, &r.W2}
		for k := 0; k < 3; k++ {
			if j, ok := owner[edge{corners[(k+1)%3], corners[k]}]; ok && j != i {
				o := recs[j]
				for _, v := range []int32{o.A, o.B, o.C} {
					if v != corners[k] && v != corners[(k+1)%3] {
						*ws[k] = v
					}
				}
			}
		}
	}
	return verts, recs
}

func (l *flat) hit(h SweepHit, ok bool) {
	l.b(ok)
	l.f(h.Fraction)
	l.v(h.Point)
	l.v(h.Normal)
	l.i(h.Triangle)
	if h.Shape != nil {
		l.i(h.Shape.Order)
	} else {
		l.i(-1)
	}
}

// meshCases: one "mesh_build" case (the map piece, then a scaled turned prop of its first 300 triangles), then
// queries and sweeps on it; the replay keeps the last built world.
func (g *goldenGen) meshCases(t *testing.T, path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m meshGolden
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	sc := m.Scenarios[0]
	tris := make([][3]V3, len(sc.Triangles))
	for i, x := range sc.Triangles {
		tris[i] = [3]V3{V3Of(x[0], x[1], x[2]), V3Of(x[3], x[4], x[5]), V3Of(x[6], x[7], x[8])}
	}
	verts, recs := buildMesh(tris, sc.Masks, sc.Surfaces, false, V3{1, 1, 1})
	mapMesh := NewMeshShape(verts, recs, 0xFFFF, nil, V3{1, 1, 1})
	// the prop: the first 300 triangles scaled by 1.25, 0.8, 1.25 (raw = unscaled), turned and placed on the walk
	pv, pr := buildMesh(tris[:300], sc.Masks, sc.Surfaces, false, V3{1, 1, 1})
	pscale := V3{1.25, 0.8, 1.25}
	origin := pv[0]
	for i := range pv {
		pv[i] = sub(pv[i], origin) // the prop's own frame: around its first vertex
	}
	scaled := make([]V3, len(pv))
	for i, p := range pv {
		scaled[i] = mul(p, pscale)
	}
	prop := NewMeshShape(scaled, pr, 0xFFFF, pv, pscale)
	t0 := sc.Ticks[len(sc.Ticks)/2].Pos
	pframe := &Body{T: V3Of(t0[0], t0[1]+0.5, t0[2]), Q: g.quat()} // the prop stands on the walk
	shapes := []*StaticShape{NewStaticShape(mapMesh, nil, 0), NewStaticShape(prop, pframe, 1)}
	g.base = shapes[:2:2]
	// obstacles near the walk: capsules (some turned), spheres, a box hull
	var in, out flat
	var obst flat
	for k := 0; k < 12; k++ {
		tk := sc.Ticks[g.r.Intn(len(sc.Ticks))]
		at := add(V3Of(tk.Pos[0], tk.Pos[1], tk.Pos[2]), g.vec(2))
		var fr *Body
		if k%3 == 0 {
			fr = &Body{T: at, Q: g.quat()}
			at = V3{}
		}
		var geo Geometry
		kind := k % 3
		switch kind {
		case 0:
			geo = &Capsule{A: add(at, V3{0, 0.3, 0}), B: add(at, V3{0, 1.5, 0}), Radius: g.s(0.2, 0.5), Mask: 0xFFFF}
		case 1:
			geo = &Sphere{Centre: add(at, V3{0, 1, 0}), Radius: g.s(0.2, 0.8), Mask: 0xFFFF}
		case 2:
			hv := make([]V3, 8)
			h := g.vec(0.6)
			for b := 0; b < 8; b++ {
				hv[b] = add(at, V3{abs32(h[0]) * float32(b&1*2-1), abs32(h[1]) * float32(b>>1&1*2-1), abs32(h[2]) * float32(b>>2&1*2-1)})
			}
			geo = &Hull{Vertices: hv, Mask: 0xFFFF}
		}
		s := NewStaticShape(geo, fr, 2+k)
		shapes = append(shapes, s)
		obst.i(kind)
		switch q := geo.(type) {
		case *Capsule:
			obst.v(q.A)
			obst.v(q.B)
			obst.f(q.Radius)
		case *Sphere:
			obst.v(q.Centre)
			obst.f(q.Radius)
		case *Hull:
			obst.vs(q.Vertices)
		}
		obst.b(fr != nil)
		if fr != nil {
			obst.v(fr.T)
			obst.q(fr.Q)
		}
	}
	world := NewStaticWorld(shapes)
	in.vs(verts)
	in.i(len(recs))
	for _, r := range recs {
		for _, x := range []int{int(r.A), int(r.B), int(r.C), int(r.W0), int(r.W1), int(r.W2), int(r.Mask), int(r.Surface)} {
			in.i(x)
		}
	}
	in.v(pscale)
	in.v(pframe.T)
	in.q(pframe.Q)
	in = append(in, obst...)
	for _, me := range []*MeshShape{mapMesh, prop} {
		out.v(me.Low)
		out.v(me.High)
		out.i(len(me.nodes))
		out.i(len(me.Vertices))
	}
	for _, s := range shapes {
		out.v(s.FatLow)
		out.v(s.FatHigh)
		out.i(s.Kind)
	}
	for i := 0; i < len(recs); i += 97 {
		tr := mapMesh.Triangle(i)
		out.v(tr.Normal)
		for _, w := range tr.Wings {
			out.v(w)
		}
	}
	g.add("mesh_build", "map", in, out)

	cats := []int{0xFFFF, 1216, 8159, 7071, 1, 64}
	for n := 0; n < 300; n++ {
		tk := sc.Ticks[g.r.Intn(len(sc.Ticks))]
		foot := add(V3Of(tk.Pos[0], tk.Pos[1], tk.Pos[2]), g.vec(0.5))
		cat := cats[g.r.Intn(len(cats))]
		// query: a box around the foot, float64 unrounded
		var lo, hi [3]float64
		for k := 0; k < 3; k++ {
			h := g.r.Float64() * 1.5
			lo[k] = float64(foot[k]) - h + g.r.Float64()*1e-3
			hi[k] = float64(foot[k]) + h
		}
		in, out = nil, nil
		for k := 0; k < 3; k++ {
			in.d(lo[k])
			in.d(hi[k])
		}
		in.i(cat)
		got := mapMesh.Query(lo, hi, cat)
		out.i(len(got))
		for _, x := range got {
			out.i(x)
		}
		bl, bh := world.Query(lo, hi), []int{}
		for _, s := range bl {
			bh = append(bh, s.Order)
		}
		out.i(len(bh))
		for _, x := range bh {
			out.i(x)
		}
		g.add("mesh_query", "map", in, out)

		// sweeps: a capsule's points (or one point) from the foot along the tick's velocity, down, or into the prop
		radius := g.s(0.2, 0.5)
		pts := []V3{{0, radius, 0}, {0, g.s(1.2, 2.0) - radius, 0}}
		if n%5 == 0 {
			pts = pts[:1]
		}
		start := add(foot, V3{0, g.s(0, 0.3), 0})
		var move V3
		switch n % 4 {
		case 0:
			move = add(scale(V3Of(tk.Vel[0], tk.Vel[1], tk.Vel[2]), g.s(0.016, 0.5)), g.vec(0.1))
		case 1:
			move = V3{g.s(-0.2, 0.2), -g.s(0.1, 2), g.s(-0.2, 0.2)}
		case 2:
			move = sub(add(pframe.T, g.vec(2)), start)
		case 3:
			move = g.vec(4)
		}
		end := add(start, move)
		opts := CastOptions{HitTouching: n%3 == 0}
		in, out = nil, nil
		in.v(start)
		in.v(end)
		in.vs(pts)
		in.f(radius)
		in.i(cat)
		in.b(opts.HitTouching)
		h1, ok1 := meshSweepPruned(shapes[0], start, end, pts, radius, cat, 1, opts, true, nil)
		out.hit(h1, ok1)
		h2, ok2 := meshSweepPruned(shapes[0], start, end, pts, radius, cat, 1, opts, false, nil)
		out.hit(h2, ok2)
		h3, ok3 := meshSweep(shapes[1], start, end, pts, radius, cat, 1, opts, nil)
		out.hit(h3, ok3)
		h4, ok4 := SceneSweepWith(world, nil, start, end, pts, radius, cat, opts)
		out.hit(h4, ok4)
		g.add("mesh_sweep", "map", in, out)
	}
}
