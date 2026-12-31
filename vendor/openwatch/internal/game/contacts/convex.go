// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

// The long functions of this file follow the client's own functions step by step.

import "math"

// The capsule against a convex polytope, against a capsule
// and against a sphere, and the pair dispatch.

const (
	edgeEpsilon         = epsilon     // : an edge x segment axis shorter than this is no axis
	parallel    float32 = 0.998782039 // xmmword_7FF78B5859A0: cos^2 of 2 degrees
)

// Shape types (shape +0x20).
const (
	KindSphere  = 0
	KindCapsule = 1
	KindHull    = 2
	KindMesh    = 3
)

// Geometry is a shape the engine keeps.
type Geometry interface {
	Kind() int
	// ShapeMask is the categories the shape stops.
	ShapeMask() int
}

// HalfEdge is one half edge of a polytope: twin as an offset to this edge's index, origin vertex, face and next
// half edge; twins sit side by side (2k, 2k + 1).
type HalfEdge struct {
	Twin, Origin, Face, Next int
}

// Hull is a convex polytope as the engine keeps it (0x50 bytes, world +0x670): its centroid (+0), vertices
// (+0x10), face planes (normal, offset; +0x18), each face's first half edge (+0x20) and the half edges (+0x28).
// The same data as chunk 0x11's polytopes, float32.
type Hull struct {
	Centroid V3
	Vertices []V3
	Planes   [][4]float32
	Faces    []int
	Edges    []HalfEdge
	Mask     int
}

// Kind implements Geometry.
func (*Hull) Kind() int { return KindHull }

// ShapeMask implements Geometry.
func (h *Hull) ShapeMask() int { return h.Mask }

// findEdge is the even half edge of the edge from vertex a to vertex b, -1 if none.
func (h *Hull) findEdge(a, b int) int {
	for k, e := range h.Edges {
		if e.Origin == a && h.Edges[k+e.Twin].Origin == b {
			return k & 0xFFFE
		}
	}
	return -1
}

func (h *Hull) normal(face int) V3 {
	return V3{h.Planes[face][0], h.Planes[face][1], h.Planes[face][2]}
}

// Sphere is a sphere shape.
type Sphere struct {
	Centre V3
	Radius float32
	Mask   int
}

// Kind implements Geometry.
func (*Sphere) Kind() int { return KindSphere }

// ShapeMask implements Geometry.
func (s *Sphere) ShapeMask() int { return s.Mask }

// Capsule is a capsule shape: the segment a..b and the radius.
type Capsule struct {
	A, B   V3
	Radius float32
	Mask   int
}

// Kind implements Geometry.
func (*Capsule) Kind() int { return KindCapsule }

// ShapeMask implements Geometry.
func (c *Capsule) ShapeMask() int { return c.Mask }

// hullFace is the segment clipped to the side planes of one face, the points within the skins kept
func hullFace(h *Hull, face int, p0, p1 V3, radius float32) Manifold {
	plane := h.Planes[face]
	n := h.normal(face)
	points := []clipPoint{
		{p0, FeatureID{face, 0, featureFace, featureVertex, 0}},
		{p1, FeatureID{face, 1, featureFace, featureVertex, 0}},
	}
	first := h.Faces[face]
	edge := first
	start := h.Vertices[h.Edges[first].Origin]
	count := 0
	for {
		following := h.Edges[edge].Next
		end := h.Vertices[h.Edges[following].Origin]
		side := cross(sub(end, start), n)
		length := dot(side, side)
		if float64(length) > tiny {
			side = scale(side, rsqrt(length))
			at := dot(side, start)
			q0, id0 := points[0].q, points[0].id
			q1, id1 := points[1].q, points[1].id
			s0 := dot(q0, side) - at
			s1 := dot(q1, side) - at
			var out []clipPoint
			if s0 <= 0 {
				out = append(out, clipPoint{q0, id0})
			}
			if s1 <= 0 {
				out = append(out, clipPoint{q1, id1})
			}
			if float32(s1*s0) < 0 {
				t := s0 / (s0 - s1)
				out = append(out, clipPoint{add(scale(sub(q1, q0), t), q0), FeatureID{edge & 0xFE, 0, featureEdge, featureEdge, 0}})
			}
			points = out
			count = len(out)
		}
		edge, start = following, end
		if count != 2 {
			return Manifold{}
		}
		if edge == first {
			break
		}
	}
	total := skin + radius
	w := plane[3]
	out := Manifold{Normal: n}
	for _, p := range points {
		separation := (dot(p.q, n) - w) - total
		if separation <= 0 {
			out.Points = append(out.Points, Point{sub(p.q, scale(n, radius)), separation, p.id})
		}
	}
	return out
}

// hullEdgeSeparation is the separation along edge x segment, the axis turned away from the centroid
func hullEdgeSeparation(h *Hull, p0, p1 V3, edge int) float32 {
	e := h.Edges[edge]
	start := h.Vertices[e.Origin]
	end := h.Vertices[h.Edges[edge+e.Twin].Origin]
	axis := cross(sub(end, start), sub(p1, p0))
	length := dot(axis, axis)
	if !(float64(length) >= edgeEpsilon) {
		return -fltMax
	}
	axis = scale(axis, rsqrt(length))
	if dot(sub(start, h.Centroid), axis) < 0 {
		axis = neg(axis)
	}
	return dot(sub(p0, start), axis)
}

// hullEdge is one point between the segment and an edge, at the middle of their closest points.
func hullEdge(h *Hull, edge int, p0, p1 V3, radius float32) Manifold {
	e := h.Edges[edge]
	start := h.Vertices[e.Origin]
	end := h.Vertices[h.Edges[edge+e.Twin].Origin]
	pa, pb := closestSegments(start, end, p0, p1)
	axis := cross(sub(end, start), sub(p1, p0))
	length := dot(axis, axis)
	if !(float64(length) >= edgeEpsilon) {
		return Manifold{}
	}
	axis = scale(axis, rsqrt(length))
	n := axis
	if dot(sub(start, h.Centroid), axis) < 0 {
		n = neg(axis)
	}
	separation := dot(sub(pb, pa), n) - (radius + skin)
	return Manifold{Normal: n, Points: []Point{{scale(add(pa, pb), 0.5), separation, FeatureID{edge & 0xFF, 0, featureEdge, featureEdge, 0}}}}
}

// CapsuleHull is the capsule against a convex polytope, both in the polytope's frame. GJK
// first; a face within 5 degrees of its normal clips the segment, else one point at the closest features. Closer
// than 5 mm (or the segment inside): separating axes.
func CapsuleHull(h *Hull, p0, p1 V3, radius float32, cache Cache) (Manifold, Cache) {
	reach := skin + radius
	g := gjk(h.Vertices, []V3{p0, p1}, cache, reach, true)
	cache = g.Cache
	if reach < g.Distance {
		return Manifold{Gap: g.Lower, HasGap: true}, cache
	}
	indexA, indexB := g.Cache.A, g.Cache.B
	full := indexA[0] != 255 && indexA[1] != 255 && indexA[2] != 255 && indexA[3] != 255
	if float64(dot(g.Normal, g.Normal)) > tiny && !(g.Distance < float32(skin*0.5)) && !full {
		normal := normalize(g.Normal)
		best, face := float32(-fltMax), 0
		for k, plane := range h.Planes {
			value := dotYX(V3{plane[0], plane[1], plane[2]}, normal)
			if value > best {
				best, face = value, k
			}
		}
		if len(h.Planes) > 0 && best > faceCos {
			m := hullFace(h, face, p0, p1, radius)
			if len(m.Points) > 0 {
				return m, cache
			}
		}
		a0, b0 := indexA[0], indexB[0]
		other, cornersA, cornersB := -1, 1, 1
		if a0 != 255 && indexA[1] != 255 {
			if indexA[2] == 255 {
				if indexA[1] != a0 {
					other, cornersA = indexA[1], 2
				}
				if indexB[1] != b0 {
					cornersB = 2
				}
			} else if indexA[3] == 255 {
				if indexA[1] != a0 {
					other, cornersA = indexA[1], 2
				} else if indexA[2] != a0 {
					other, cornersA = indexA[2], 2
				}
				if indexB[1] != b0 || indexB[2] != b0 {
					cornersB = 2
				}
			}
		}
		var aIndex, aType int
		if cornersA == 1 {
			aIndex, aType = a0, featureVertex
		} else if found := h.findEdge(a0, other); found >= 0 {
			aIndex, aType = found&0xFF, featureEdge
		} else {
			aIndex, aType = 0, 3
		}
		bIndex, bType := 0, featureEdge
		if cornersB == 1 {
			bIndex, bType = b0, featureVertex
		}
		point := Point{sub(g.PointB, scale(normal, radius)), g.Distance - reach, FeatureID{aIndex, bIndex, aType, bType, 0}}
		return Manifold{Normal: normal, Points: []Point{point}}, cache
	}
	// Separating axes: the faces, then the edges whose faces the segment's direction separates.
	best, feature, kind := float32(-fltMax), -1, featureVertex
	for k := range h.Planes {
		pl := h.normal(k)
		d0, d1 := dot(p0, pl), dot(p1, pl)
		m := d1
		if d0 < d1 {
			m = d0
		}
		separation := m - h.Planes[k][3]
		if reach < separation {
			return Manifold{}, cache
		}
		if best < separation {
			best, feature, kind = separation, k, featureFace
		}
	}
	seg := sub(p1, p0)
	slack := float32(0.5 * touch)
	for k := 0; k < len(h.Edges); k += 2 {
		e := h.Edges[k]
		if float32(dot(h.normal(h.Edges[k+e.Twin].Face), seg)*dot(h.normal(e.Face), seg)) >= 0 {
			continue
		}
		separation := hullEdgeSeparation(h, p0, p1, k)
		if reach < separation {
			return Manifold{}, cache
		}
		if float32(float32(best*edgeTolerance)+slack) < separation {
			best, feature, kind = separation, k, featureEdge
		}
	}
	switch kind {
	case featureFace:
		return hullFace(h, feature, p0, p1, radius), cache
	case featureEdge:
		return hullEdge(h, feature, p0, p1, radius), cache
	}
	return Manifold{}, cache
}

// unitOrX is d * rsqrt(dd), or (1, 0, 0) when dd is not above TINY.
func unitOrX(d V3, dd float32) V3 {
	if float64(dd) > tiny {
		return scale(d, rsqrt(dd))
	}
	return V3{1, 0, 0}
}

// CapsuleCapsule is capsule A (a0..a1, ra) against capsule B; the normal points from A to B. Nearly parallel
// segments (cos^2 >= 0.998782) give a point for each end of A, else one point between the closest points.
func CapsuleCapsule(a0, a1 V3, ra float32, b0, b1 V3, rb float32) Manifold {
	d1, d2, r := sub(a1, a0), sub(b1, b0), sub(a0, b0)
	total := rb + ra
	totalSq := float32(total * total)
	a, e, b := dot(d1, d1), dot(d2, d2), dot(d2, d1)
	c, f := dot(r, d1), dot(r, d2)
	if !splatTiny(a) || !splatTiny(e) {
		pa, pb := a0, b0
		if !splatTiny(a) {
			if splatTiny(e) {
				pb = add(scale(d2, clamp01(f/e)), b0)
			}
		} else {
			pa = add(scale(d1, clamp01(-c/a)), a0)
		}
		d := sub(pb, pa)
		dd := dot(d, d)
		if !(dd <= totalSq) {
			return Manifold{}
		}
		distance := float32(math.Sqrt(float64(dd)))
		n := unitOrX(d, dd)
		h := float32(float32(distance+ra)-rb) * 0.5
		return Manifold{Normal: n, Points: []Point{{add(scale(n, h), pa), distance - total, FeatureID{}}}}
	}
	cosSq := float32(b*b) / float32(e*a)
	if cosSq < parallel {
		ia, ie := rsqrt(a), rsqrt(e)
		u1, u2 := scale(d1, ia), scale(d2, ie)
		cosine, cu, fu := dot(u2, u1), dot(u1, r), dot(u2, r)
		s := clamp01(float32(float32(float32(float32(fu*cosine)-cu)*ia) / (1.0 - cosSq)))
		t := (float32(s*b) + f) / e
		if t < 0 {
			s, t = clamp01(-c/a), 0
		} else if t > 1 {
			s, t = clamp01((b-c)/a), 1
		}
		pb := add(scale(d2, t), b0)
		pa := add(scale(d1, s), a0)
		d := sub(pb, pa)
		dd := dot(d, d)
		if !(dd <= totalSq) {
			return Manifold{}
		}
		aIndex, aType := 0, featureEdge
		if s == 0 {
			aIndex, aType = 0, featureVertex
		} else if s == 1 {
			aIndex, aType = 1, featureVertex
		}
		bIndex, bType := 0, featureEdge
		if t == 0 {
			bIndex, bType = 0, featureVertex
		} else if t == 1 {
			bIndex, bType = 1, featureVertex
		}
		distance := float32(math.Sqrt(float64(dd)))
		n := unitOrX(d, dd)
		h := float32(float32(distance+ra)-rb) * 0.5
		point := Point{add(scale(n, h), pa), distance - total, FeatureID{aIndex, bIndex, aType, bType, 0}}
		return Manifold{Normal: n, Points: []Point{point}}
	}
	// Nearly parallel: each end of A against B.
	var out Manifold
	var acc V3
	var nearest []V3
	for k, q := range [2]V3{a0, a1} {
		t := dot(sub(q, b0), d2) / e
		var onA, onB V3
		var ident FeatureID
		if t <= 0 || t >= 1 {
			bIndex := 1
			onB = b1
			if t <= 0 {
				onB, bIndex = b0, 0
			}
			s := dot(sub(onB, a0), d2) / b
			var aIndex, aType int
			switch {
			case s <= 0:
				onA, aIndex, aType = a0, 0, featureVertex
			case s >= 1:
				onA, aIndex, aType = a1, 1, featureVertex
			default:
				onA, aIndex, aType = add(scale(d1, s), a0), 0, featureEdge
			}
			ident = FeatureID{aIndex, bIndex, aType, featureVertex, 0}
		} else {
			onB, onA = add(scale(d2, t), b0), q
			ident = FeatureID{k, 0, featureVertex, featureEdge, 0}
		}
		nearest = append(nearest, onA)
		d := sub(onB, onA)
		dd := dot(d, d)
		if !(dd <= totalSq) {
			continue
		}
		var position V3
		var separation float32
		if float64(dd) > tiny {
			distance := float32(math.Sqrt(float64(dd)))
			h := float32(float32(distance+ra)-rb) * 0.5
			position = add(scale(scale(d, rsqrt(dd)), h), onA)
			separation = distance - total
		} else {
			h := float32(ra-rb) * 0.5
			position = add(V3{h, float32(h * 0.0), float32(h * 0.0)}, onA)
			separation = -total
		}
		out.Points = append(out.Points, Point{position, separation, ident})
		acc = add(acc, d)
	}
	length := dot(acc, acc)
	out.Normal = unitOrX(acc, length)
	if len(out.Points) == 2 && nearest[0] == nearest[1] {
		out.Points = out.Points[:1]
	}
	return out
}

// CapsuleSphere is capsule A against a sphere; the normal points from the capsule to the sphere. The segment's
// point nearest the centre.
func CapsuleSphere(a0, a1 V3, ra float32, centre V3, rb float32) Manifold {
	e := sub(a1, a0)
	along := dot(sub(centre, a0), e)
	var pa V3
	if along <= 0 {
		pa = a0
	} else {
		length := dot(e, e)
		if length <= along {
			pa = a1
		} else {
			pa = add(scale(e, along/length), a0)
		}
	}
	gap := sub(centre, pa)
	gg := dot(gap, gap)
	var distance float32
	if float64(gg) > tiny {
		distance = float32(math.Sqrt(float64(gg)))
	}
	total := rb + ra
	if total < distance {
		return Manifold{}
	}
	if float64(distance) < epsilon { // centre on the segment: a normal square to it
		axis := normalize(e)
		var n V3
		if axis[2] > 0.5 {
			n = V3{axis[2], 0, -axis[0]}
		} else {
			n = V3{axis[1], -axis[0], 0}
		}
		return Manifold{Normal: normalize(n), Points: []Point{{pa, -total, FeatureID{}}}}
	}
	n := V3{gap[0] / distance, gap[1] / distance, gap[2] / distance}
	position := scale(add(scale(n, ra-rb), add(pa, centre)), 0.5)
	return Manifold{Normal: n, Points: []Point{{position, distance - total, FeatureID{}}}}
}

// Body is a shape's body frame: translation and rotation quaternion.
type Body struct {
	T V3
	Q Quat
}

// placed is a shape point in the world: rotate by the body's quaternion, then add its translation.
func placed(p V3, f Body) V3 { return add(rotate(f.Q, p), f.T) }

// ConvexManifold is the manifold in the world of a convex pair, A's type >= B's: capsules and
// spheres meet in the world frame; a polytope meets the other shape in its own frame and the result goes back to
// the world.
func ConvexManifold(a Geometry, fa Body, b Geometry, fb Body, cache Cache) (Manifold, Cache) {
	switch ga := a.(type) {
	case *Capsule:
		a0, a1 := placed(ga.A, fa), placed(ga.B, fa)
		switch gb := b.(type) {
		case *Sphere:
			return CapsuleSphere(a0, a1, ga.Radius, placed(gb.Centre, fb), gb.Radius), cache
		case *Capsule:
			b0, b1 := placed(gb.A, fb), placed(gb.B, fb)
			return CapsuleCapsule(a0, a1, ga.Radius, b0, b1, gb.Radius), cache
		}
	case *Hull:
		if gb, ok := b.(*Capsule); ok {
			inside := func(p V3) V3 { return unrotate(fa.Q, sub(placed(p, fb), fa.T)) }
			m, c := CapsuleHull(ga, inside(gb.A), inside(gb.B), gb.Radius, cache)
			for i := range m.Points {
				m.Points[i].Position = add(rotate(fa.Q, m.Points[i].Position), fa.T)
			}
			m.Normal = rotate(fa.Q, m.Normal)
			return m, c
		}
	}
	return Manifold{}, cache
}
