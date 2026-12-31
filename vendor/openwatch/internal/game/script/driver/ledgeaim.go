// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"
	"openwatch/internal/game/barred"

	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// The grapple's ledge assist on the map's navigation, after commit ab904ec2
// (driver/physics.go LedgeAim, navCaster).

var _ nodes.LedgeFinder = (*BodyWorld)(nil)

// Barred implements nav.BarredCaster.
func (c navCaster) Barred(from, to [3]float32) bool {
	f := [3]float64{float64(from[0]), float64(from[1]), float64(from[2])}
	t := [3]float64{float64(to[0]), float64(to[1]), float64(to[2])}
	_, answer := barred.Query(c.w.barredHeight(), c.w.barredAreas(), c.w.barredCast(), f, t)
	return answer
}

// LedgeAim implements nodes.LedgeFinder: the client's ledge finder on the map's navigation, its
// casts the map's shots layer (Cast with no filter); false for a world without navigation or collision, or a map with no ledge
// near the aim. The aim is the unit vector from the origin to the wall point under the ledge's edge (nav.Result.Hit, the
// finder's third output); the ledge is the candidate's +0x20.
func (w *BodyWorld) LedgeAim(origin, dir expr.Vec3, q nodes.LedgeQuery) (aim, ledge expr.Vec3, found bool) {
	if w.Nav == nil || w.Collision == nil {
		return
	}
	p := nav.Params{
		Range: float32(q.Range), Angle: float32(q.Angle), AngleScale: float32(q.AngleScale),
		FovV: float32(q.FovV), FovH: float32(q.FovH),
	}
	from := [3]float32{float32(origin.X), float32(origin.Y), float32(origin.Z)}
	d := [3]float32{float32(dir.X), float32(dir.Y), float32(dir.Z)}
	r, ok := w.Nav.Find(navCaster{w}, from, d, p)
	if !ok {
		return
	}
	v := [3]float64{float64(r.Hit[0] - from[0]), float64(r.Hit[1] - from[1]), float64(r.Hit[2] - from[2])}
	size := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
	if size < 1e-18 {
		return
	}
	ledge = expr.Vec3{X: float64(r.Anchor[0]), Y: float64(r.Anchor[1]), Z: float64(r.Anchor[2])}
	return expr.Vec3{X: expr.F32(v[0] / size), Y: expr.F32(v[1] / size), Z: expr.F32(v[2] / size)}, ledge, true
}

// navCaster casts the ledge finder's segments against the map.
type navCaster struct{ w *BodyWorld }

func (c navCaster) Cast(from, to [3]float32) (hit, normal [3]float32, blocked bool) {
	d := [3]float64{float64(to[0] - from[0]), float64(to[1] - from[1]), float64(to[2] - from[2])}
	length := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
	if length <= 0 {
		return
	}
	origin := expr.Vec3{X: float64(from[0]), Y: float64(from[1]), Z: float64(from[2])}
	dir := expr.Vec3{X: d[0] / length, Y: d[1] / length, Z: d[2] / length}
	p, n, ok := c.w.Cast(origin, dir, length, 0)
	if !ok {
		return
	}
	return [3]float32{float32(p.X), float32(p.Y), float32(p.Z)}, [3]float32{float32(n.X), float32(n.Y), float32(n.Z)}, true
}

var _ nodes.GrappleFinder = (*BodyWorld)(nil)

// grappleMarkupTag is the tag of the map's markup spheres a FindGrapple search adds when m_checkMarkupConstraints is set, and
// grappleMarkupRadius their radius (the search; the 's tests 0x0D600000000006B4 with
// and writes 3.0, rule 2).
const (
	grappleMarkupTag    = 0x0D600000000006B4
	grappleMarkupRadius = 3.0
)

// FindGrapple implements nodes.GrappleFinder: the client's ledge finder on the map's navigation with
// the search's parameters and constraints; false for a
// world without navigation or collision, or no ledge. The hang point is the candidate's +0x20 (nav.Result.Anchor, the
// finder's fourth output), the ledge its point (nav.Result.Candidate, the fifth), the attach point the wall point under the
// edge (nav.Result.Hit, the third). Without kill volumes the way down from a ledge is not checked (the parameters' +0x180).
func (w *BodyWorld) FindGrapple(q nodes.GrappleQuery) (nodes.GrappleFound, bool) {
	if w.Nav == nil || w.Collision == nil {
		return nodes.GrappleFound{}, false
	}
	p := nav.DefaultParams()
	p.Range, p.Angle, p.AngleScale = float32(q.Range), float32(q.Angle), float32(q.Bias)
	for _, s := range q.Spheres {
		rule := nav.SphereOutside
		if s.Inside {
			rule = nav.SphereInside
		}
		p.Spheres = append(p.Spheres, nav.Sphere{Center: f32Vec(s.Center), Radius: float32(s.Radius), Rule: rule})
	}
	if q.Markup {
		for _, e := range w.TaggedEntities(nodes.TagFilter{Any: []uint64{grappleMarkupTag}}) {
			if at, ok := w.Fact("STUConfigVarGetEntityPosition", e, nil, nil); ok {
				if v, isVec := at.(expr.Vec3); isVec {
					p.Spheres = append(p.Spheres, nav.Sphere{Center: f32Vec(v), Radius: grappleMarkupRadius, Rule: nav.SphereAny})
				}
			}
		}
	}
	for _, s := range q.Sights {
		p.Sights = append(p.Sights, nav.Sight{From: f32Vec(s.From), To: f32Vec(s.To)})
	}
	var cast nav.Caster = navCaster{w}
	if !q.KillVolumes {
		cast = unbarredCaster{navCaster{w}}
	}
	r, ok := w.Nav.Find(cast, f32Vec(q.From), f32Vec(q.Dir), p)
	if !ok {
		return nodes.GrappleFound{}, false
	}
	vec := func(v [3]float32) expr.Vec3 { return expr.Vec3{X: float64(v[0]), Y: float64(v[1]), Z: float64(v[2])} }
	return nodes.GrappleFound{Hang: vec(r.Anchor), Ledge: vec(r.Candidate), Attach: vec(r.Hit)}, true
}

// unbarredCaster casts as navCaster and answers no kill-volume query (nav.BarredCaster): the finder then keeps a ledge whatever
// is below it.
type unbarredCaster struct{ c navCaster }

func (u unbarredCaster) Cast(from, to [3]float32) (hit, normal [3]float32, blocked bool) {
	return u.c.Cast(from, to)
}

func f32Vec(v expr.Vec3) [3]float32 { return [3]float32{float32(v.X), float32(v.Y), float32(v.Z)} }
