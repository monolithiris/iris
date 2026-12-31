// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import (
	"encoding/json"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// The client's contact solver port (OpenWatchClient crates/ow-world/src/contacts) replays these cases, one per
// function call: inputs and outputs as flat lists of numbers (float32 lanes as their bits, float64 as its bits,
// ints as they are), so the replay compares bit for bit. OW_CONTACTS_GOLDEN=<dir> writes contacts_golden.json there;
// OW_CONTACTS_MAP=<mover_map_golden.json> (the mover's map piece golden) adds cases on that map's triangles near its
// walk ticks.

type goldenCase struct {
	F   string   `json:"f"`
	Src string   `json:"src"` // "rand" or "map"
	In  []uint64 `json:"in"`
	Out []uint64 `json:"out"`
}

type flat []uint64

func (l *flat) f(x float32) { *l = append(*l, uint64(math.Float32bits(x))) }
func (l *flat) d(x float64) { *l = append(*l, math.Float64bits(x)) }
func (l *flat) i(x int)     { *l = append(*l, uint64(int64(x))) }
func (l *flat) b(x bool) {
	if x {
		l.i(1)
	} else {
		l.i(0)
	}
}
func (l *flat) v(a V3) { l.f(a[0]); l.f(a[1]); l.f(a[2]) }
func (l *flat) vs(a []V3) {
	l.i(len(a))
	for _, p := range a {
		l.v(p)
	}
}
func (l *flat) q(a Quat) { l.f(a[0]); l.f(a[1]); l.f(a[2]); l.f(a[3]) }
func (l *flat) cache(c Cache) {
	l.f(c.Metric)
	for k := 0; k < 4; k++ {
		l.i(c.A[k])
	}
	for k := 0; k < 4; k++ {
		l.i(c.B[k])
	}
}
func (l *flat) manifold(m Manifold) {
	l.v(m.Normal)
	l.i(len(m.Points))
	for _, p := range m.Points {
		l.v(p.Position)
		l.f(p.Separation)
		for _, x := range p.ID {
			l.i(x)
		}
	}
	l.b(m.HasGap)
	l.d(m.Gap)
}

type goldenGen struct {
	r     *rand.Rand
	cases []goldenCase
	base  []*StaticShape // the meshCases map mesh and prop (pr7 bodyCases)
}

func (g *goldenGen) add(f, src string, in, out flat) {
	if out == nil {
		out = flat{} // an empty output list, not JSON null
	}
	g.cases = append(g.cases, goldenCase{F: f, Src: src, In: in, Out: out})
}

func (g *goldenGen) s(lo, hi float64) float32 { return float32(lo + g.r.Float64()*(hi-lo)) }
func (g *goldenGen) vec(m float64) V3         { return V3{g.s(-m, m), g.s(-m, m), g.s(-m, m)} }
func (g *goldenGen) quat() Quat {
	q := [4]float64{g.r.NormFloat64(), g.r.NormFloat64(), g.r.NormFloat64(), g.r.NormFloat64()}
	n := math.Sqrt(q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3])
	return Quat{float32(q[0] / n), float32(q[1] / n), float32(q[2] / n), float32(q[3] / n)}
}

func (g *goldenGen) vecCases() {
	for n := 0; n < 300; n++ {
		a, b, c, p := g.vec(10), g.vec(10), g.vec(10), g.vec(10)
		if n%10 == 0 {
			b = a // degenerate lanes
		}
		x := g.s(-20, 20)
		if n%7 == 0 {
			x = 0
		}
		q := g.quat()
		if n%5 == 0 {
			q = Identity
		}
		var in, out flat
		in.v(a)
		in.v(b)
		out.f(dot(a, b))
		out.f(dotYX(a, b))
		out.v(cross(a, b))
		g.add("dot_cross", "rand", in, out)
		in, out = nil, nil
		in.f(x)
		out.f(rsqrt(maxps(x, -x)))
		out.f(recipEstimate(x))
		out.f(recip3(x))
		out.f(guardedInverse(x))
		out.f(atan2Approx(a[0], x))
		out.f(zeroMinus(x))
		out.f(plusZero(x))
		out.b(splatTiny(x))
		out.f(clamp01(x))
		in.f(a[0])
		g.add("scalar", "rand", in, out)
		in, out = nil, nil
		in.v(a)
		in.q(q)
		out.v(normalize(a))
		out.v(rotate(q, a))
		out.v(unrotate(q, a))
		out.v(absVec(a))
		out.v(identityPoint(a))
		cols := columns(q)
		out.v(cols[0])
		out.v(cols[1])
		out.v(cols[2])
		out.v(transform(a, Matrix(b, q)))
		in.v(b)
		g.add("vec_quat", "rand", in, out)
		in, out = nil, nil
		in.v(a)
		in.v(b)
		in.v(c)
		in.v(p)
		pa, pb := closestSegments(a, b, c, p)
		out.v(pa)
		out.v(pb)
		out.v(ClosestOnTriangle(a, b, c, p))
		g.add("closest", "rand", in, out)
	}
}

func (g *goldenGen) triangle(corners [3]V3, wings [3]V3, has [3]bool, index int) *Triangle {
	return NewTriangle(corners, wings, has, index, 0, 1)
}

func triIn(in *flat, t *Triangle) {
	for k := 0; k < 3; k++ {
		in.v(t.Corners[k])
	}
	for k := 0; k < 3; k++ {
		in.v(t.Wings[k])
	}
	for k := 0; k < 3; k++ {
		in.b(t.Has[k])
	}
	in.i(t.Index)
}

// capsuleTriangle dumps one call and a warm started second call on a slightly moved capsule.
func (g *goldenGen) capsuleTriangle(src string, t *Triangle, p0, p1 V3, radius float32) {
	cache := NoCache
	for round := 0; round < 2; round++ {
		var in, out flat
		triIn(&in, t)
		in.v(p0)
		in.v(p1)
		in.f(radius)
		in.cache(cache)
		m, c := CapsuleTriangle(t, p0, p1, radius, cache)
		var tn flat
		tn.v(t.Normal)
		tn.v(t.Top)
		tn.v(t.Bottom)
		sides := t.neighbourNormals()
		tn.v(sides[0])
		tn.v(sides[1])
		tn.v(sides[2])
		out = append(out, tn...)
		out.manifold(m)
		out.cache(c)
		g.add("capsule_triangle", src, in, out)
		cache = c
		d := g.vec(0.02)
		p0, p1 = add(p0, d), add(p1, d)
	}
}

func (g *goldenGen) gjkCase(src string, a, b []V3, reach float32, hasReach bool) {
	cache := NoCache
	for round := 0; round < 2; round++ {
		var in, out flat
		in.vs(a)
		in.vs(b)
		in.cache(cache)
		in.f(reach)
		in.b(hasReach)
		r := gjk(a, b, cache, reach, hasReach)
		out.cache(r.Cache)
		out.f(r.Distance)
		out.d(r.Lower)
		out.v(r.Normal)
		out.v(r.PointA)
		out.v(r.PointB)
		out.i(r.Iterations)
		out.i(r.Exit)
		g.add("gjk", src, in, out)
		cache = r.Cache
		d := g.vec(0.05)
		for i := range b {
			b[i] = add(b[i], d)
		}
	}
}

func (g *goldenGen) castCase(src string, a []V3, ra float32, b []V3, rb float32, tr V3, tMax float32, opts CastOptions, fa, fb *[2]interface{}) {
	var in, out flat
	in.vs(a)
	in.f(ra)
	in.vs(b)
	in.f(rb)
	in.v(tr)
	in.f(tMax)
	in.b(opts.HitTouching)
	in.b(opts.Shrink)
	frames := [2]*Frame{}
	for k, f := range []*[2]interface{}{fa, fb} {
		if f == nil {
			in.b(false)
			continue
		}
		in.b(true)
		t, q := f[0].(V3), f[1].(Quat)
		in.v(t)
		in.q(q)
		m := Matrix(t, q)
		frames[k] = &m
	}
	for _, full := range []bool{false, true} {
		res, ok := ShapeCast(a, ra, b, rb, tr, tMax, opts, frames[0], frames[1], full)
		out.b(ok)
		out.f(res.Fraction)
		out.v(res.Point)
		out.v(res.Normal)
	}
	g.add("shape_cast", src, in, out)
}

func (g *goldenGen) randomCases() {
	for n := 0; n < 300; n++ {
		corners := [3]V3{g.vec(2), g.vec(2), g.vec(2)}
		var wings [3]V3
		var has [3]bool
		for k := 0; k < 3; k++ {
			has[k] = g.r.Intn(3) != 0
			if has[k] {
				mid := scale(add(corners[k], corners[(k+1)%3]), 0.5)
				wings[k] = add(mid, g.vec(1.5))
			} else {
				wings[k] = corners[(k+2)%3]
			}
		}
		t := g.triangle(corners, wings, has, n)
		// a capsule near the triangle: centre within 1 m of a point on it
		centre := add(ClosestOnTriangle(corners[0], corners[1], corners[2], g.vec(2)), g.vec(0.8))
		if n%5 == 4 {
			centre = add(corners[g.r.Intn(3)], g.vec(0.5)) // around a corner: the vertex branch
		}
		axis := g.vec(1)
		if n%3 == 0 {
			axis = V3{0, g.s(0.2, 0.7), 0}
		}
		p0, p1 := sub(centre, axis), add(centre, axis)
		radius := g.s(0.1, 0.6)
		g.capsuleTriangle("rand", t, p0, p1, radius)
		g.gjkCase("rand", corners[:], []V3{p0, p1}, radius+skin, n%2 == 0)
		var fb *[2]interface{}
		if n%4 == 1 {
			fb = &[2]interface{}{g.vec(0.3), g.quat()}
		} else if n%4 == 2 {
			fb = &[2]interface{}{g.vec(0.3), Identity}
		}
		g.castCase("rand", corners[:], 0, []V3{p0, p1}, radius, g.vec(1.5), 1, CastOptions{HitTouching: n%5 == 0, Shrink: n%2 == 0}, nil, fb)
	}
}

type mapGolden struct {
	Scenarios []struct {
		Triangles [][9]float64 `json:"triangles"`
		Ticks     []struct {
			Pos [3]float64 `json:"pos"`
			Vel [3]float64 `json:"vel"`
		} `json:"ticks"`
	} `json:"scenarios"`
}

func (g *goldenGen) mapCases(t *testing.T, path string) {
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m mapGolden
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	sc := m.Scenarios[0]
	tris := make([][3]V3, len(sc.Triangles))
	for i, x := range sc.Triangles {
		tris[i] = [3]V3{V3Of(x[0], x[1], x[2]), V3Of(x[3], x[4], x[5]), V3Of(x[6], x[7], x[8])}
	}
	// wings: the far corner of the triangle sharing the edge (same corner bits, either direction)
	type edge struct{ a, b V3 }
	owner := map[edge][]int{}
	for i, c := range tris {
		for k := 0; k < 3; k++ {
			owner[edge{c[k], c[(k+1)%3]}] = append(owner[edge{c[k], c[(k+1)%3]}], i)
		}
	}
	built := make([]*Triangle, len(tris))
	for i, c := range tris {
		var wings [3]V3
		var has [3]bool
		for k := 0; k < 3; k++ {
			wings[k] = c[(k+2)%3]
			for _, j := range owner[edge{c[(k+1)%3], c[k]}] {
				if j == i {
					continue
				}
				o := tris[j]
				for e := 0; e < 3; e++ {
					if o[e] != c[k] && o[e] != c[(k+1)%3] {
						wings[k], has[k] = o[e], true
					}
				}
				break
			}
		}
		built[i] = g.triangle(c, wings, has, i)
	}
	for n := 0; n < 300 && len(sc.Ticks) > 0; n++ {
		tk := sc.Ticks[g.r.Intn(len(sc.Ticks))]
		foot := add(V3Of(tk.Pos[0], tk.Pos[1], tk.Pos[2]), g.vec(0.3))
		radius := g.s(0.25, 0.5)
		height := g.s(1.2, 2.0)
		p0 := add(foot, V3{0, radius, 0})
		p1 := add(foot, V3{0, height - radius, 0})
		centre := scale(add(p0, p1), 0.5)
		// a triangle within 2 m of the capsule
		var near []int
		for i, tr := range built {
			q := ClosestOnTriangle(tr.Corners[0], tr.Corners[1], tr.Corners[2], centre)
			if d := sub(q, centre); dot(d, d) < 4 {
				near = append(near, i)
			}
		}
		if len(near) == 0 {
			continue
		}
		tr := built[near[g.r.Intn(len(near))]]
		if n%2 == 1 {
			// "map-touch": the capsule moved onto the chosen triangle (its lowest point within a few cm of the
			// closest point, on either side of the skin), so the contact branches see real map geometry.
			q := ClosestOnTriangle(tr.Corners[0], tr.Corners[1], tr.Corners[2], p0)
			if n%4 == 3 {
				q = tr.Corners[g.r.Intn(3)] // a corner: the vertex branch
			}
			out := add(scale(tr.Normal, radius+g.s(-0.03, 0.03)), g.vec(0.05))
			d := sub(add(q, out), p0)
			p0, p1 = add(p0, d), add(p1, d)
		}
		g.capsuleTriangle("map", tr, p0, p1, radius)
		g.gjkCase("map", tr.Corners[:], []V3{p0, p1}, radius+skin, n%2 == 0)
		vel := V3Of(tk.Vel[0], tk.Vel[1], tk.Vel[2])
		tr2 := add(scale(vel, float32(1.0/62.5)), g.vec(0.1))
		if n%2 == 1 {
			tr2 = add(scale(tr.Normal, -g.s(0.05, 0.5)), g.vec(0.1)) // into the triangle
		}
		g.castCase("map", tr.Corners[:], 0, []V3{p0, p1}, radius, tr2, 1, CastOptions{HitTouching: false, Shrink: true}, nil, nil)
	}
}

func TestDumpContactsGolden(t *testing.T) {
	dir := os.Getenv("OW_CONTACTS_GOLDEN")
	if dir == "" {
		t.Skip("OW_CONTACTS_GOLDEN not set")
	}
	g := &goldenGen{r: rand.New(rand.NewSource(174))}
	g.vecCases()
	g.randomCases()
	if path := os.Getenv("OW_CONTACTS_MAP"); path != "" {
		g.mapCases(t, path)
	}
	g.slice6Cases()
	if path := os.Getenv("OW_CONTACTS_MAP"); path != "" {
		g.meshCases(t, path)
	}
	g.slice7Cases()
	if path := os.Getenv("OW_CONTACTS_MAP"); path != "" {
		g.bodyCases(t, path)
	}
	counts := map[string]int{}
	for _, c := range g.cases {
		counts[c.F+"/"+c.Src]++
	}
	t.Logf("cases %v", counts)
	raw, err := json.Marshal(map[string]interface{}{"cases": g.cases})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "contacts_golden.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}
