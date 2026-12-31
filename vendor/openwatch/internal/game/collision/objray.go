// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"math"

	"openwatch/internal/game/props"
)

// ObjectBody is a map object's model shapes where the object stands, for the rays (shots, the statescript's casts) that its
// walls and doors stop.
type ObjectBody struct {
	Shapes             []props.Shape
	Translation, Scale props.Vec
	Rotation           props.Quat
	// Frames, when set, holds for each shape the frame of the node it hangs on, in model space, and then the shape is in that
	// node's frame (props.Rig.Local); nil for a shape in model space. A loop that moves the nodes every tick (match.idleLoop) so
	// moves no shape, and a mesh keeps the one search tree of its points (treeOf). Never changed once the body is made.
	Frames []*props.Frame
}

// Rotate turns v by the quaternion q (x, y, z, w), or by its inverse.
func Rotate(q props.Quat, v [3]float64, inverse bool) [3]float64 { return rotate(q, v, inverse) }

// rotate turns v by the quaternion q (x, y, z, w); inverse turns it the other way.
func rotate(q props.Quat, v [3]float64, inverse bool) [3]float64 {
	x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
	if inverse {
		x, y, z = -x, -y, -z
	}
	// v + 2w (u x v) + 2 u x (u x v), u = (x, y, z)
	cx, cy, cz := y*v[2]-z*v[1], z*v[0]-x*v[2], x*v[1]-y*v[0]
	dx, dy, dz := y*cz-z*cy, z*cx-x*cz, x*cy-y*cx
	return [3]float64{v[0] + 2*(w*cx+dx), v[1] + 2*(w*cy+dy), v[2] + 2*(w*cz+dz)}
}

// Ray is the distance along a ray to the first face of the object's shapes within length that stops the category; ok is false
// when nothing is hit. The triangle is the mesh's, or for a polytope a triangle on the face that was hit.
func (b *ObjectBody) Ray(origin, direction [3]float64, length float64, category int) (float64, TriInfo, bool) {
	return b.ray(origin, direction, length, category, false)
}

// GroundRay is Ray for the character's ground probe, which meets a mesh triangle from its front only: the client's probe passes the
// back of one. MEASURED (run 20261206-142330-bc_obj428): a body inside Hanamura's object 0x800002C9 (a mesh closed underneath,
// its bottom faces 1.294 m up with their normals down) stood on the floor at 1.000 on the client, where a two-sided ray stood it
// on the bottom face's back; walked into from outside, the object stopped the client's body at its side as the server's. A hull,
// a sphere or a capsule is met only where the ray enters it, either way.
func (b *ObjectBody) GroundRay(origin, direction [3]float64, length float64, category int) (float64, TriInfo, bool) {
	return b.ray(origin, direction, length, category, true)
}

// ray is Ray, and GroundRay with front.
func (b *ObjectBody) ray(origin, direction [3]float64, length float64, category int, front bool) (float64, TriInfo, bool) {
	side := 0.0 // which way a met mesh face turns to the ray in model space: 0 either, 1 its front (rayTriangleSide)
	if front {
		side = 1
		if b.Scale[0]*b.Scale[1]*b.Scale[2] < 0 {
			side = -1 // a mirrored body turns its faces' fronts to the other side of their model-space winding
		}
		// The body's scale is the only mirror: a node frame (Frames, props.nodeFrame) is a translation and a unit quaternion, read
		// with no scale, so its determinant is +1 and it keeps a face's front.
	}
	// The ray in the model's space: the same distances, since the transform is linear.
	local := func(v [3]float64, point bool) [3]float64 {
		if point {
			v = [3]float64{v[0] - float64(b.Translation[0]), v[1] - float64(b.Translation[1]), v[2] - float64(b.Translation[2])}
		}
		v = rotate(b.Rotation, v, true)
		for k := range v {
			if s := float64(b.Scale[k]); s != 0 {
				v[k] /= s
			}
		}
		return v
	}
	o, dModel := local(origin, true), local(direction, false)
	d := dModel
	best, found := math.Inf(1), false
	var hit TriInfo
	world := func(p [3]float64) [3]float64 {
		for k := range p {
			p[k] *= float64(b.Scale[k])
		}
		p = rotate(b.Rotation, p, false)
		return [3]float64{p[0] + float64(b.Translation[0]), p[1] + float64(b.Translation[1]), p[2] + float64(b.Translation[2])}
	}
	modelSpace, model := o, world
	for k, s := range b.Shapes {
		o, world := modelSpace, model
		if k < len(b.Frames) && b.Frames[k] != nil {
			f := b.Frames[k]
			t := [3]float64{float64(f.T[0]), float64(f.T[1]), float64(f.T[2])}
			o = rotate(f.Q, [3]float64{modelSpace[0] - t[0], modelSpace[1] - t[1], modelSpace[2] - t[2]}, true)
			d = rotate(f.Q, dModel, true)
			world = func(p [3]float64) [3]float64 {
				p = rotate(f.Q, p, false)
				return model([3]float64{p[0] + t[0], p[1] + t[1], p[2] + t[2]})
			}
		} else {
			d = dModel
		}
		normal := func(n [3]float64) [3]float64 { // a face's normal to the world: the node's turn, then the body's
			if k < len(b.Frames) && b.Frames[k] != nil {
				n = rotate(b.Frames[k].Q, n, false)
			}
			return rotate(b.Rotation, n, false)
		}
		switch s.Kind {
		case props.Mesh:
			if s.Mask&category == 0 {
				continue // the body's own mask, as the other shapes': a mesh whose body the category does not meet is not met by its triangles' masks alone
			}
			if tree := treeOf(&s); tree != nil {
				if t, n := tree.raySide(&s, o, d, length, category, side); n >= 0 && t < best {
					r := s.Records[n]
					a, bb, c := s.Vertices[r.A], s.Vertices[r.B], s.Vertices[r.C]
					best, found = t, true
					hit = TriInfo{A: world(vec64(a)), B: world(vec64(bb)), C: world(vec64(c)), Number: n, Mask: int(r.Mask), Surface: int(r.Surface), Part: int(s.Node)}
				}
				continue
			}
			for n, r := range s.Records {
				if int(r.Mask)&category == 0 {
					continue
				}
				a, bb, c := s.Vertices[r.A], s.Vertices[r.B], s.Vertices[r.C]
				if t, ok := rayTriangleSide(o, d, a, bb, c, side); ok && t >= 0 && t <= length && t < best {
					best, found = t, true
					hit = TriInfo{A: world(vec64(a)), B: world(vec64(bb)), C: world(vec64(c)), Number: n, Mask: int(r.Mask), Surface: int(r.Surface), Part: int(s.Node)}
				}
			}
		case props.Hull:
			if s.Mask&category == 0 {
				continue
			}
			enter, plane, ok := rayPolytope(o, d, s.Planes)
			if !ok || enter < 0 || enter > length || enter >= best {
				continue
			}
			best, found = enter, true
			point := world([3]float64{o[0] + d[0]*enter, o[1] + d[1]*enter, o[2] + d[2]*enter})
			hit = faceTriangle(point, normal([3]float64{float64(plane[0]), float64(plane[1]), float64(plane[2])}))
			hit.Mask = s.Mask
			hit.Part = int(s.Node)
		case props.Sphere, props.Capsule:
			// a round shape (Winston's Barrier Projector 003:1C3 is one sphere of radius 5) is met where the ray enters it; a ray
			// that starts inside meets it nowhere, as a hull (rayPolytope). HYPOTHESIS for the client's inside rule, kept the same
			// as the hull's; before, these kinds were met by no ray at all (hk3).
			if s.Mask&category == 0 {
				continue
			}
			enter, out, ok := rayRound(o, d, s)
			if !ok || enter > length || enter >= best {
				continue
			}
			best, found = enter, true
			point := world([3]float64{o[0] + d[0]*enter, o[1] + d[1]*enter, o[2] + d[2]*enter})
			hit = faceTriangle(point, normal(out))
			hit.Mask = s.Mask
			hit.Part = int(s.Node)
		}
	}
	return best, hit, found
}

// rayRound is where a ray enters a sphere (Centre, Radius) or a capsule (the segment A-B swept by Radius) and the outward
// normal there; ok is false when it misses, or starts inside (enter < 0).
func rayRound(o, d [3]float64, s props.Shape) (float64, [3]float64, bool) {
	r := float64(s.Radius)
	if s.Kind == props.Sphere {
		t, ok := raySphereEnter(o, d, vec64(s.Centre), r)
		if !ok {
			return 0, [3]float64{}, false
		}
		return t, sub(add(o, scale(d, t)), vec64(s.Centre)), true
	}
	a, b := vec64(s.A), vec64(s.B)
	if inCapsule(o, a, b, r) {
		return 0, [3]float64{}, false
	}
	best, ok := math.Inf(1), false
	var normal [3]float64
	for _, c := range [2][3]float64{a, b} { // the caps
		if t, met := raySphereEnter(o, d, c, r); met && t < best {
			best, ok, normal = t, true, sub(add(o, scale(d, t)), c)
		}
	}
	// the side: |(p - a) x axis|^2 = r^2 |axis|^2 with the foot between the ends
	axis := sub(b, a)
	aa := dot(axis, axis)
	if aa > 1e-12 {
		m := sub(o, a)
		dd, md := dot(d, axis), dot(m, axis)
		qa := dot(d, d)*aa - dd*dd
		qb := dot(m, d)*aa - md*dd
		qc := dot(m, m)*aa - md*md - r*r*aa
		if disc := qb*qb - qa*qc; qa > 1e-12 && disc >= 0 {
			t := (-qb - math.Sqrt(disc)) / qa
			if foot := (md + t*dd) / aa; t >= 0 && foot >= 0 && foot <= 1 && t < best {
				p := add(o, scale(d, t))
				best, ok, normal = t, true, sub(p, add(a, scale(axis, foot)))
			}
		}
	}
	return best, normal, ok
}

// raySphereEnter is where a ray (d of unit length or not: t in its units) enters a sphere; false when it misses or starts
// inside.
func raySphereEnter(o, d, c [3]float64, r float64) (float64, bool) {
	m := sub(o, c)
	qa, qb, qc := dot(d, d), dot(m, d), dot(m, m)-r*r
	if qc <= 0 || qa < 1e-12 {
		return 0, false // inside (or on) the sphere, or no direction
	}
	disc := qb*qb - qa*qc
	if disc < 0 {
		return 0, false
	}
	t := (-qb - math.Sqrt(disc)) / qa
	return t, t >= 0
}

// inCapsule reports whether a point is within r of the segment a-b.
func inCapsule(p, a, b [3]float64, r float64) bool {
	axis := sub(b, a)
	foot := 0.0
	if aa := dot(axis, axis); aa > 1e-12 {
		foot = math.Max(0, math.Min(1, dot(sub(p, a), axis)/aa))
	}
	q := sub(p, add(a, scale(axis, foot)))
	return dot(q, q) <= r*r
}

func add(a, b [3]float64) [3]float64 { return [3]float64{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func sub(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func scale(a [3]float64, k float64) [3]float64 {
	return [3]float64{a[0] * k, a[1] * k, a[2] * k}
}

func vec64(v props.Vec) [3]float64 { return [3]float64{float64(v[0]), float64(v[1]), float64(v[2])} }

func cross(a, b [3]float64) [3]float64 {
	return [3]float64{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

func dot(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

// rayTriangleBoth is Moller-Trumbore for a triangle seen from either side.
func rayTriangleBoth(o, d [3]float64, a, b, c props.Vec) (float64, bool) {
	return rayTriangleSide(o, d, a, b, c, 0)
}

// rayTriangleSide is Moller-Trumbore for a triangle seen from either side (side 0), from its front (side 1: the side its winding
// a, b, c turns counter-clockwise, (b-a) x (c-a) toward the ray's origin) or from its back (side -1).
func rayTriangleSide(o, d [3]float64, a, b, c props.Vec, side float64) (float64, bool) {
	av, bv, cv := vec64(a), vec64(b), vec64(c)
	e1 := [3]float64{bv[0] - av[0], bv[1] - av[1], bv[2] - av[2]}
	e2 := [3]float64{cv[0] - av[0], cv[1] - av[1], cv[2] - av[2]}
	p := cross(d, e2)
	det := dot(e1, p) // -d . ((b-a) x (c-a)): above 0 when the ray meets the front
	if math.Abs(det) < 1e-12 || det*side < 0 {
		return 0, false
	}
	inv := 1 / det
	tv := [3]float64{o[0] - av[0], o[1] - av[1], o[2] - av[2]}
	u := dot(tv, p) * inv
	if u < 0 || u > 1 {
		return 0, false
	}
	q := cross(tv, e1)
	v := dot(d, q) * inv
	if v < 0 || u+v > 1 {
		return 0, false
	}
	return dot(e2, q) * inv, true
}

// rayPolytope is where a ray enters a convex polytope (planes: normal and offset, outside n.p > offset) and the plane it enters
// by; ok is false when it misses, or starts inside.
func rayPolytope(o, d [3]float64, planes [][4]float32) (float64, [4]float32, bool) {
	enter, exit := math.Inf(-1), math.Inf(1)
	var entry [4]float32
	for _, p := range planes {
		n := [3]float64{float64(p[0]), float64(p[1]), float64(p[2])}
		denom := dot(n, d)
		distance := float64(p[3]) - dot(n, o) // positive while the origin is inside the plane
		if math.Abs(denom) < 1e-12 {
			if distance < 0 {
				return 0, entry, false
			}
			continue
		}
		t := distance / denom
		if denom < 0 { // entering
			if t > enter {
				enter, entry = t, p
			}
		} else if t < exit {
			exit = t
		}
	}
	if enter > exit || math.IsInf(enter, -1) {
		return 0, entry, false
	}
	return enter, entry, true
}

// faceTriangle is a triangle on the plane through point with that normal, wound so that its normal is it.
func faceTriangle(point, normal [3]float64) TriInfo {
	length := math.Sqrt(dot(normal, normal))
	if length == 0 {
		length = 1
	}
	n := [3]float64{normal[0] / length, normal[1] / length, normal[2] / length}
	ref := [3]float64{0, 1, 0}
	if math.Abs(n[1]) > 0.9 {
		ref = [3]float64{1, 0, 0}
	}
	u := cross(ref, n) // across the face
	v := cross(n, u)   // (u x v) is along n
	b := [3]float64{point[0] + u[0], point[1] + u[1], point[2] + u[2]}
	c := [3]float64{point[0] + v[0], point[1] + v[1], point[2] + v[2]}
	return TriInfo{A: point, B: b, C: c}
}
