// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

// The long functions of this file follow the client's own functions step by step.

import "math"

// The capsule against one triangle of a mesh.

// Engine constants.
const (
	skin          float32 = 0.00999999978 // the triangle's radius (xmmword_7FF78B585A30), also the speculative margin
	touch         float32 = 0.00499999989 // closer than this the GJK normal is not trusted (xmmword_7FF78B586460)
	faceCos       float32 = 0.99619472    // 5 degrees
	flatCos       float32 = 0.999390841   // 2 degrees: a clip point on an edge to a flat neighbour is left to it
	edgeTolerance float32 = 0.899999976
	edgeSlop      float32 = 0.00249999994
	bend          float32 = 0.0349065848 // 2 degrees of dihedral angle
	halfPi        float32 = 1.57079637
	pi            float32 = 3.14159274
	atanK         float32 = 0.280000001
)

// Feature types of a manifold point's id.
const (
	featureFace   = 0
	featureEdge   = 1
	featureVertex = 2
)

// FeatureID is a manifold point's feature id: A index, B index, A type, B type and the upper dword (the triangle).
type FeatureID [5]int

// Triangle is a mesh triangle as the engine fetches it: its corners, for each edge k (corner k to
// corner k+1) the far corner of the neighbour across it (its own third corner when there is none) and whether
// there is one, the triangle's number, its surface and mask.
type Triangle struct {
	Corners [3]V3
	Wings   [3]V3
	Has     [3]bool
	Index   int
	Surface int
	Mask    int
	Normal  V3
	// Top and Bottom are the corners' max and min per lane as maxps / minps take them (the sweep's AABB filter).
	Top, Bottom V3

	sides    [3]V3
	hasSides bool
}

// NewTriangle makes a triangle from its corners and wings.
func NewTriangle(corners, wings [3]V3, has [3]bool, index, surface, mask int) *Triangle {
	t := &Triangle{Corners: corners, Wings: wings, Has: has, Index: index, Surface: surface, Mask: mask}
	v0, v1, v2 := corners[0], corners[1], corners[2]
	t.Normal = normalize(cross(sub(v1, v0), sub(v2, v0)))
	for k := 0; k < 3; k++ {
		t.Top[k] = maxps(maxps(v0[k], v1[k]), v2[k])
		t.Bottom[k] = minps(minps(v0[k], v1[k]), v2[k])
	}
	return t
}

// neighbourNormals is the normal of the neighbour across each edge; with no neighbour, the
// triangle's own reversed.
func (t *Triangle) neighbourNormals() [3]V3 {
	if !t.hasSides {
		v, w := t.Corners, t.Wings
		t.sides = [3]V3{
			normalize(cross(sub(v[1], w[0]), sub(v[0], w[0]))),
			normalize(cross(sub(v[2], w[1]), sub(v[1], w[1]))),
			normalize(cross(sub(v[0], w[2]), sub(v[2], w[2]))),
		}
		t.hasSides = true
	}
	return t.sides
}

// Point is a manifold point: where, its separation, its feature id.
type Point struct {
	Position   V3
	Separation float32
	ID         FeatureID
}

// Manifold is a normal and its points. Gap is set when there are no points because the shapes were beyond reach:
// their core distance (within float32 noise; the sweep reads it to skip casts that cannot hit).
type Manifold struct {
	Normal V3
	Points []Point
	Gap    float64
	HasGap bool
}

// atan2Approx is the engine's atan2: z / (1 + 0.28 z^2) and its complement.
func atan2Approx(y, x float32) float32 {
	if x == 0 {
		if y > 0 {
			return halfPi
		}
		if y == 0 {
			return 0
		}
		return -halfPi
	}
	z := y / x
	if abs32(z) < 1 {
		angle := z / (float32(float32(z*atanK)*z) + 1.0)
		if x >= 0 {
			return angle
		}
		if y >= 0 {
			return angle + pi
		}
		return angle - pi
	}
	angle := halfPi - z/(float32(z*z)+atanK)
	if y >= 0 {
		return angle
	}
	return angle - pi
}

func abs32(x float32) float32 { return float32(math.Abs(float64(x))) }

// splatTiny is TINY < (a*a + a*a) + a*a: the engine tests a scalar for zero as the squared length of its splat.
func splatTiny(a float32) bool {
	sq := float32(a * a)
	return float64(float32(sq+sq)+sq) > tiny
}

// clamp01 clamps with the SIMD semantics of maxps and minps, so it is not the builtin min and max.
func clamp01(x float32) float32 { return maxps(0, minps(x, 1)) }

// closestSegments is the closest points of two segments.
func closestSegments(a0, a1, b0, b1 V3) (V3, V3) {
	d1 := sub(a1, a0)
	d2 := sub(b1, b0)
	r := sub(a0, b0)
	a := dot(d1, d1)
	e := dot(d2, d2)
	nz1, nz2 := splatTiny(a), splatTiny(e)
	var pa, pb V3
	if !nz1 && !nz2 {
		pa, pb = a0, b0
	} else {
		f := dot(r, d2)
		var s, t float32
		if !nz1 {
			s, t = 0, clamp01(f/e)
		} else {
			c := dot(r, d1)
			if !nz2 {
				t, s = 0, clamp01(-c/a)
			} else {
				b := dot(d2, d1)
				denominator := float32(e*a) - float32(b*b)
				if splatTiny(denominator) {
					s = clamp01((float32(b*f) - float32(c*e)) / denominator)
				} else {
					s = 0
				}
				t = (float32(b*s) + f) / e
				if t < 0 {
					t, s = 0, clamp01(-c/a)
				} else if t > 1 {
					t, s = 1, clamp01((b-c)/a)
				}
			}
		}
		pa = add(scale(d1, s), a0)
		pb = add(scale(d2, t), b0)
	}
	gap := sub(pb, pa)
	if !(float64(dot(gap, gap)) > tiny) {
		return pa, pa
	}
	n := normalize(gap)
	return add(scale(n, 0.0), pa), sub(pb, scale(n, 0.0))
}

type clipPoint struct {
	q  V3
	id FeatureID
}

// clip keeps what is inside one side plane of the triangle; the crossing is added as a point of that edge.
// The n points kept are out[:n], in an array: faceContact clips three times for every triangle it meets.
func clip(points [2]clipPoint, side V3, offset float32, edge int) (out [3]clipPoint, n int) {
	q0, id0 := points[0].q, points[0].id
	q1, id1 := points[1].q, points[1].id
	s0 := dot(q0, side) - offset
	s1 := dot(q1, side) - offset
	if s0 <= 0 {
		out[n], n = clipPoint{q0, id0}, n+1
	}
	if s1 <= 0 {
		out[n], n = clipPoint{q1, id1}, n+1
	}
	if float32(s1*s0) < 0 {
		t := s0 / (s0 - s1)
		out[n], n = clipPoint{add(scale(sub(q1, q0), t), q0), FeatureID{edge, 0, featureEdge, featureEdge, 0}}, n+1
	}
	return out, n
}

func neg3(a V3, flip bool) V3 {
	if flip {
		return neg(a)
	}
	return a
}

// faceContact is the capsule's segment clipped to the triangle's prism: up to two points along
// the face normal.
func faceContact(tri *Triangle, p0, p1 V3, radius float32, flip bool) Manifold {
	v := tri.Corners
	n := tri.Normal
	points := [2]clipPoint{
		{p0, FeatureID{0, 0, featureFace, featureVertex, tri.Index}},
		{p1, FeatureID{0, 1, featureFace, featureVertex, tri.Index}},
	}
	for k := 0; k < 3; k++ {
		side := normalize(cross(sub(v[(k+1)%3], v[k]), n))
		kept, count := clip(points, side, float32(dot(side, v[k])+skin), k)
		if count < 2 {
			return Manifold{}
		}
		points = [2]clipPoint{kept[0], kept[1]}
	}
	normal := neg3(n, flip)
	sides := tri.neighbourNormals()
	total := skin + radius
	out := Manifold{Normal: normal}
	for _, p := range points {
		if p.id[2] == featureEdge && float64(dot(sides[p.id[0]], n)) > float64(flatCos) {
			continue
		}
		separation := dot(sub(p.q, v[0]), normal)
		if separation <= total {
			out.Points = append(out.Points, Point{sub(p.q, scale(normal, radius)), separation - total, p.id})
		}
	}
	return out
}

// edgeSeparation is the separation along edge x segment, the axis turned away from the third corner
func edgeSeparation(tri *Triangle, p0, p1 V3, edge int) float32 {
	v := tri.Corners
	k1 := edge + 1
	if k1 > 2 {
		k1 = 0
	}
	k2 := k1 + 1
	if k2 > 2 {
		k2 = 0
	}
	axis := cross(sub(v[k1], v[edge]), sub(p1, p0))
	length := dot(axis, axis)
	if !(float64(length) > tiny) {
		return -fltMax
	}
	axis = scale(axis, rsqrt(length))
	if dot(sub(v[edge], v[k2]), axis) < 0 {
		axis = neg(axis)
	}
	return dot(sub(p0, v[edge]), axis)
}

// edgeContact is the capsule's segment against one edge, when they overlap.
func edgeContact(tri *Triangle, p0, p1 V3, radius float32, edge int) Manifold {
	v := tri.Corners
	k1 := edge + 1
	if k1 > 2 {
		k1 = 0
	}
	k2 := k1 + 1
	if k2 > 2 {
		k2 = 0
	}
	pa, pb := closestSegments(v[edge], v[k1], p0, p1)
	axis := cross(sub(v[k1], v[edge]), sub(p1, p0))
	length := dot(axis, axis)
	if !(float64(length) > tiny) {
		return Manifold{}
	}
	axis = scale(axis, rsqrt(length))
	n := axis
	if dot(sub(v[edge], v[k2]), axis) < 0 {
		n = neg(axis)
	}
	separation := dot(sub(pb, pa), n) - (skin + radius)
	if separation > 0 {
		return Manifold{}
	}
	return Manifold{Normal: n, Points: []Point{{sub(pb, scale(n, radius)), separation, FeatureID{edge, 0, featureEdge, featureEdge, 0}}}}
}

// CapsuleTriangle is the manifold of the capsule (segment p0..p1, radius) against one triangle, both in the mesh's
// frame, and the triangle's GJK simplex for the next call.
func CapsuleTriangle(tri *Triangle, p0, p1 V3, radius float32, cache Cache) (Manifold, Cache) {
	seg := sub(p1, p0)
	if !(float64(dot(seg, seg)) > tiny) {
		return Manifold{}, cache
	}
	v := tri.Corners
	n := tri.Normal
	centre := scale(add(p0, p1), 0.5)
	if dot(sub(centre, v[0]), n) < 0 {
		return Manifold{}, cache // one sided: the capsule's centre is behind the triangle
	}
	reach := radius + skin
	g := gjk(v[:], []V3{p0, p1}, cache, reach, true)
	cache = g.Cache
	if reach < g.Distance {
		return Manifold{Gap: g.Lower, HasGap: true}, cache
	}
	sides := tri.neighbourNormals()
	indexA, indexB := g.Cache.A, g.Cache.B
	count := 4
	if indexA[3] == 255 {
		for k := 0; k < 4; k++ {
			if indexA[k] == 255 {
				count = k
				break
			}
		}
	}
	if float64(dot(g.Normal, g.Normal)) > tiny && !(g.Distance < touch) && count != 4 {
		normal := normalize(g.Normal)
		if dot(n, normal) > faceCos {
			face := faceContact(tri, p0, p1, radius, false)
			if len(face.Points) > 0 {
				return face, cache
			}
		}
		var onA [3]int
		var onB [2]int
		for k := 0; k < count; k++ {
			onA[indexA[k]] = 1
			onB[indexB[k]] = 1
		}
		cornersA := onA[2] + onA[1] + onA[0]
		var aIndex, aType int
		switch cornersA {
		case 1:
			k := indexA[0]
			before := 2
			if k > 0 {
				before = k - 1
			}
			after := 0
			if k != 2 {
				after = k + 1
			}
			if tri.Has[before] && dot(cross(normal, sides[before]), sub(v[k], v[before])) < 0 {
				return Manifold{}, cache
			}
			if tri.Has[k] && dot(cross(normal, sides[k]), sub(v[after], v[k])) < 0 {
				return Manifold{}, cache
			}
			aIndex, aType = k, featureVertex
		case 2:
			var edge, other int
			switch {
			case onA[0] == 1 && onA[1] == 1:
				edge, other = 0, 1
			case onA[1] == 1 && onA[2] == 1:
				edge, other = 1, 2
			default:
				edge, other = 2, 0
			}
			if tri.Has[edge] && dot(cross(normal, sides[edge]), sub(v[other], v[edge])) < 0 {
				return Manifold{}, cache
			}
			aIndex, aType = edge, featureEdge
		default:
			aIndex, aType = 0, featureFace
		}
		bIndex, bType := 0, featureEdge
		if onB[0]+onB[1] == 1 {
			bIndex, bType = indexB[0], featureVertex
		}
		point := Point{sub(g.PointB, scale(normal, radius)), g.Distance - reach, FeatureID{aIndex, bIndex, aType, bType, tri.Index}}
		return Manifold{Normal: normal, Points: []Point{point}}, cache
	}
	// Too close for the GJK normal: separating axes, the face against the three edge x segment axes.
	best, feature, kind := float32(-fltMax), -1, featureVertex
	faceSeparation := minps(dot(sub(p0, v[0]), n), dot(sub(p1, v[0]), n))
	if best < faceSeparation {
		best, feature, kind = faceSeparation, 0, featureFace
	}
	directions := [3]V3{normalize(sub(v[1], v[0])), normalize(sub(v[2], v[1])), normalize(sub(v[0], v[2]))}
	for edge := 0; edge < 3; edge++ {
		separation := edgeSeparation(tri, p0, p1, edge)
		if !(float32(edgeTolerance*best)+edgeSlop < separation) {
			continue
		}
		side := sides[edge]
		angle := atan2Approx(dot(cross(side, n), directions[edge]), dot(side, n))
		if tri.Has[edge] {
			if angle >= -bend {
				continue
			}
			if !(angle >= bend) && float32(dot(side, seg)*dot(n, seg)) >= 0 {
				continue
			}
		}
		best, feature, kind = separation, edge, featureEdge
	}
	switch kind {
	case featureFace:
		return faceContact(tri, p0, p1, radius, feature != 0), cache
	case featureEdge:
		return edgeContact(tri, p0, p1, radius, feature), cache
	}
	return Manifold{}, cache
}
