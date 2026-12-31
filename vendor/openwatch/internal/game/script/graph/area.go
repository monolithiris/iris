// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"math"

	"openwatch/internal/game/script/data"
)

// KillVolume is a damage area that a map's entity chunk places (STUECDamageAreaInstanceData): its placeable, the identifier of the game
// modes it stands in, an
// amount and two flag bytes, and the boxes of the area it names. The client kills in none, its query 0xC1F280 counts those with the first byte set; what the amount and the flags
// mean is not proven (docs/MAP-OBJECTS.md, "Kill volumes").
type KillVolume struct {
	// Placeable is the flat index of its entity (its chunk index over the map's placeable 0). Identifier is one a game mode must list
	// for the volume to stand in it, 0 for every mode.
	Placeable  int
	Identifier uint64
	Amount     float64
	Flags      [2]byte
	Area       []Box
}

// Shape is the kind of a shape of a map's area: the client makes boxes, spheres and capsules from the area chunk (0x1B49940).
type Shape int

const (
	BoxShape Shape = iota
	SphereShape
	CapsuleShape
)

// Box is a shape of a map's area, in world space; an area is a list of them. A box (Shape BoxShape, the zero value): its rotation
// (a quaternion, x y z w) takes the box's own axes to the world's, Centre is where it is and Half its half extents along its
// own axes. A sphere: Centre and Radius. A capsule: Rotation and Centre as a box's, the segment Length long along its own y axis
// (centred) and Radius around it.
type Box struct {
	Shape    Shape
	Rotation [4]float64
	Centre   [3]float64
	Half     [3]float64
	Length   float64
	Radius   float64
}

// Contains reports whether the point is inside the shape, its surface outside, as the client's shape tests (vt+8 of each shape,
// inside when above 0 at 0xDB4E40): a box 0x1AB60B0 (-1 unless every part of the point in the box's axes is below its half
// extent in magnitude), a sphere 0x1AB67C0 (the squared distance below r^2), a capsule 0x1AB6180 (half length = length * 0.5:
// within the radius of the segment). The point's offset from the centre is turned by the inverse of the rotation (its
// conjugate). A part that is not a number is never inside.
func (b Box) Contains(point [3]float64) bool {
	switch b.Shape {
	case SphereShape:
		d := 0.0
		for i := range 3 {
			d += (point[i] - b.Centre[i]) * (point[i] - b.Centre[i])
		}
		return d < b.Radius*b.Radius
	case CapsuleShape:
		l := b.local(point)
		y := max(abs(l[1])-b.Length*0.5, 0)
		return l[0]*l[0]+y*y+l[2]*l[2] < b.Radius*b.Radius
	}
	for i, part := range b.local(point) {
		if !(abs(part) < b.Half[i]) {
			return false
		}
	}
	return true
}

// local is a world point in the shape's own axes, from its centre.
func (b Box) local(point [3]float64) [3]float64 {
	x, y, z, w := -b.Rotation[0], -b.Rotation[1], -b.Rotation[2], b.Rotation[3]
	v := [3]float64{point[0] - b.Centre[0], point[1] - b.Centre[1], point[2] - b.Centre[2]}
	t := [3]float64{2 * (y*v[2] - z*v[1]), 2 * (z*v[0] - x*v[2]), 2 * (x*v[1] - y*v[0])}
	return [3]float64{
		v[0] + w*t[0] + (y*t[2] - z*t[1]),
		v[1] + w*t[1] + (z*t[0] - x*t[2]),
		v[2] + w*t[2] + (x*t[1] - y*t[0]),
	}
}

// SegmentEntry is where along the segment from..to (0..1) it first is in the shape; false when it never is. Each shape answers as
// the client's entry of that shape (vt+0x10; FLT_MAX for none): a box 0x1AB6840, a sphere 0x1AB7080, a capsule 0x1AB6A20.
func (b Box) SegmentEntry(from, to [3]float64) (float64, bool) {
	a, c := b.local(from), b.local(to)
	switch b.Shape {
	case SphereShape:
		return sphereSegmentEntry(a, c, [3]float64{}, b.Radius)
	case CapsuleShape:
		return capsuleEntry(a, c, b.Length*0.5, b.Radius)
	}
	return boxEntry(a, c, b.Half)
}

// AreaEntry is the entry of an area, the client's 0x1ACE010: the least t over its shapes' entries (FLT_MAX, none, when none is
// entered).
func AreaEntry(shapes []Box, from, to [3]float64) (float64, bool) {
	best, found := 0.0, false
	for _, b := range shapes {
		if t, in := b.SegmentEntry(from, to); in && (!found || t < best) {
			best, found = t, true
		}
	}
	return best, found
}

// parallel is the client's box entry's limit (FLT_EPSILON) under which a segment runs along an axis of the box.
const parallel = 1.1920929e-07

// boxEntry is the client's box entry 0x1AB6840 on the segment a..c in the box's axes (half extents h): the slabs from t = 0 and
// FLT_MAX; a part of the segment's direction under [parallel] in magnitude misses when the start is out of that slab (below -h
// or above h), else the slab's two times narrow the span, which must stay non-empty (lo <= hi). The entry is the span's start when
// it is at most 1.
func boxEntry(a, c, h [3]float64) (float64, bool) {
	lo, hi := 0.0, math.MaxFloat32
	for i := range 3 {
		d := c[i] - a[i]
		if abs(d) < parallel {
			if a[i] < -h[i] || a[i] > h[i] {
				return 0, false
			}
			continue
		}
		t0, t1 := (-h[i]-a[i])/d, (h[i]-a[i])/d
		if t0 > t1 {
			t0, t1 = t1, t0
		}
		lo, hi = max(lo, t0), min(hi, t1)
		if lo > hi {
			return 0, false
		}
	}
	return lo, lo <= 1
}

// sphereSegmentEntry is the client's sphere entry 0x1AB7080 (its segment test 0x184DA90) of the segment a..c against the sphere
// at o of radius r: a start strictly inside (squared distance below r^2) enters at 0. A start outside with the end strictly inside
// enters at b/L - sqrt(q/L) (L the squared length, b the start-to-centre offset along the segment, q = r^2 - (|o-a|^2 - b^2/L)),
// or at 1 when q is below 0. Both outside: the segment must point towards the centre (b above 0), the centre must lie before the
// end (the end-to-centre offset along the segment below 0) and q must be above 0; then it enters at the same time.
func sphereSegmentEntry(a, c, o [3]float64, r float64) (float64, bool) {
	var f, g, d [3]float64
	for i := range 3 {
		f[i], g[i], d[i] = o[i]-a[i], o[i]-c[i], c[i]-a[i]
	}
	r2 := r * r
	if dot(f, f) < r2 {
		return 0, true
	}
	l, b := dot(d, d), dot(f, d)
	if dot(g, g) < r2 {
		q := r2 - (dot(f, f) - b*b/l)
		if q < 0 {
			return 1, true
		}
		return b/l - math.Sqrt(q/l), true
	}
	if b <= 0 || dot(g, d) >= 0 {
		return 0, false
	}
	q := r2 - (dot(f, f) - b*b/l)
	if q <= 0 {
		return 0, false
	}
	return b/l - math.Sqrt(q/l), true
}

// sphereEntry is the first t in 0..1 at which a + (c - a) t is within r of the centre o.
func sphereEntry(a, c, o [3]float64, r float64) (float64, bool) {
	var d, f [3]float64
	for i := range 3 {
		d[i], f[i] = c[i]-a[i], a[i]-o[i]
	}
	qa, qb, qc := dot(d, d), 2*dot(f, d), dot(f, f)-r*r
	if qc <= 0 {
		return 0, true
	}
	if qa == 0 {
		return 0, false
	}
	disc := qb*qb - 4*qa*qc
	if disc < 0 {
		return 0, false
	}
	t := (-qb - math.Sqrt(disc)) / (2 * qa)
	return t, t >= 0 && t <= 1
}

// capsuleEntry is the first t in 0..1 at which a + (c - a) t (in the capsule's axes) is within r of the segment y in -h..h, as
// the client's capsule entry 0x1AB6A20 (vt+0x10 of the capsule, vtable 0x27AA0B0; radius +0x64, half length +0x60) gives it: a
// start strictly inside the capsule's bounding cylinder (x^2 + z^2 below r^2 and |y| below h + r, the end caps' corners too)
// enters at 0; else the cast of the point against the capsule (0xDDBEB0, tolerance 0.005; HYPOTHESIS: its time of impact is the
// exact one) is the first of the side (the infinite cylinder within the segment's span) and the two end spheres. The area's
// entry 0x1ACE010 takes the least over its shapes (FLT_MAX: none).
func capsuleEntry(a, c [3]float64, h, r float64) (float64, bool) {
	if a[0]*a[0]+a[2]*a[2] < r*r && abs(a[1]) < h+r {
		return 0, true
	}
	best, found := 0.0, false
	take := func(t float64, ok bool) {
		if ok && (!found || t < best) {
			best, found = t, true
		}
	}
	take(sphereEntry(a, c, [3]float64{0, h, 0}, r))
	take(sphereEntry(a, c, [3]float64{0, -h, 0}, r))
	dx, dz := c[0]-a[0], c[2]-a[2]
	qa, qb, qc := dx*dx+dz*dz, 2*(a[0]*dx+a[2]*dz), a[0]*a[0]+a[2]*a[2]-r*r
	side := func(t float64) {
		if t >= 0 && t <= 1 && abs(a[1]+(c[1]-a[1])*t) <= h {
			take(t, true)
		}
	}
	if qc <= 0 {
		side(0)
	} else if qa > 0 {
		if disc := qb*qb - 4*qa*qc; disc >= 0 {
			side((-qb - math.Sqrt(disc)) / (2 * qa))
		}
	}
	return best, found
}

func dot(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

// ContainedIn reports whether the point is inside any of the shapes.
func ContainedIn(boxes []Box, point [3]float64) bool {
	for _, b := range boxes {
		if b.Contains(point) {
			return true
		}
	}
	return false
}

// readNumbers copies a list of numbers into out: what the list lacks stays as it is, what it has too many is left.
func readNumbers(out []float64, v any) {
	list := data.Lst(v)
	for i := range min(len(out), len(list)) {
		out[i] = data.Float(list[i])
	}
}

// frameOf is a record's place: its "position", "rotation" (a quaternion, x y z w) and "scale", zeros for what it leaves out.
func frameOf(record data.Object) (position [3]float64, rotation [4]float64, scale [3]float64) {
	readNumbers(position[:], record["position"])
	readNumbers(rotation[:], record["rotation"])
	readNumbers(scale[:], record["scale"])
	return position, rotation, scale
}

// boxesOf is the shapes of a record's "area": a list of {rotation, centre, half} (a box), {shape "sphere", centre, radius} and
// {shape "capsule", rotation, centre, length, radius} (graphmap.areaRecord).
func boxesOf(v any) []Box {
	var out []Box
	for _, item := range data.Lst(v) {
		o := data.Obj(item)
		var b Box
		switch o["shape"] {
		case "sphere":
			b.Shape, b.Rotation = SphereShape, [4]float64{0, 0, 0, 1}
		case "capsule":
			b.Shape = CapsuleShape
		}
		b.Length, b.Radius = data.Float(o["length"]), data.Float(o["radius"])
		readNumbers(b.Rotation[:], o["rotation"])
		readNumbers(b.Centre[:], o["centre"])
		readNumbers(b.Half[:], o["half"])
		out = append(out, b)
	}
	return out
}
