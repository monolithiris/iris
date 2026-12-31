// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package path is the routes of the map: a chain of waypoints, each holding the cubic of the segment that leaves it, as the client
// builds and walks them. The
// client measures a segment with a table of 30 lengths and inverts it with another; both are kept as they are, including their
// quirk (the table samples t = 1/30 .. 29/30 but is read as t = i/29, so a segment is about 3 % shorter than its arc), because
// the distances the payload's graph computes and the places the clients draw must agree with the client's own.
package path

import "math"

// Vec is a point or a direction.
type Vec = [3]float32

const (
	samples = 30
	step    = float32(0.033333335) // 1/30 as the client holds it
	half    = float32(0.016666668)
	inverse = float32(0.03448276) // 1/29
)

// Waypoint is what a route needs of a waypoint: its segment's coefficients (P(s) = A s^3 + B s^2 + C s + D, s in [0, 1]) and its
// up vector (the Y axis of its world transform: the cart's orientation blends the two of a segment).
type Waypoint struct {
	A, B, C, D Vec
	Up         Vec
}

// segment is a cubic with its two tables.
type segment struct {
	a, b, c, d Vec
	length     [samples]float32 // length[i]: the length up to sample i
	param      [samples]float32 // param[i]: the s at which the length is i/29 of the whole
}

// Route is a chain of segments.
type Route struct {
	segments []segment
	ups      []Vec // one more than there are segments
	total    float32
}

// New is the route through these waypoints, in chain order; the last one only ends the chain (its own segment is not walked).
// A single waypoint has no segment and no length.
func New(chain []Waypoint) *Route {
	r := &Route{}
	for i, w := range chain {
		r.ups = append(r.ups, w.Up)
		if i == len(chain)-1 {
			break
		}
		s := newSegment(w.A, w.B, w.C, w.D)
		r.segments = append(r.segments, s)
		r.total = s.length[samples-1] + r.total
	}
	return r
}

// Length is the route's length in the client's units.
func (r *Route) Length() float32 { return r.total }

// Segments is the number of segments.
func (r *Route) Segments() int { return len(r.segments) }

// SegmentLength is the length of segment k (what the editor stores in the waypoint as m_distanceToNextPoint).
func (r *Route) SegmentLength(k int) float32 { return r.segments[k].length[samples-1] }

// SegmentEnd is the distance at which segment k ends (the start of the next): the checkpoints of a route.
func (r *Route) SegmentEnd(k int) float32 {
	var d float32
	for i := 0; i <= k && i < len(r.segments); i++ {
		d += r.segments[i].length[samples-1]
	}
	return d
}

func rsqrt(x float32) float32 { return float32(1 / math.Sqrt(float64(x))) }

// speedLength is the length of a speed vector, the client's way (a reciprocal square root with one Newton step).
func speedLength(v Vec) float32 {
	sq := (v[1]*v[1] + v[0]*v[0]) + v[2]*v[2]
	if !(sq > 1.1754944e-36) {
		return 0
	}
	r := rsqrt(sq)
	return sq * ((3 - sq*(r*r)) * (r * 0.5))
}

// velocity is the derivative of the cubic at t: (((3A)t)t + (2B)t) + C, per lane.
func velocity(a, b, c Vec, t float32) Vec {
	var out Vec
	for k := range out {
		out[k] = (((3*a[k])*t)*t + (2*b[k])*t) + 1*c[k]
	}
	return out
}

func newSegment(a, b, c, d Vec) segment {
	s := segment{a: a, b: b, c: c, d: d}
	prev := speedLength(velocity(a, b, c, 0))
	var acc float32
	t := step
	for i := 1; i < samples; i++ {
		cur := speedLength(velocity(a, b, c, t))
		t += step
		acc = ((prev * step) + acc) + ((cur - prev) * half)
		s.length[i] = acc
		prev = cur
	}
	whole := s.length[samples-1]
	for i := 0; i < samples; i++ {
		s.param[i] = invert(&s.length, whole*(float32(i)*inverse))
	}
	return s
}

// lerp reads a 30-entry table at x (in index units); past the ends it extrapolates over the two equal entries.
func lerp(table *[samples]float32, x float32) float32 {
	i := int(x) // truncation, as
	clamp := func(v int) int { return min(max(v, 0), samples-1) }
	i0, i1 := clamp(i), clamp(i+1)
	f := x - float32(i)
	return (1-f)*table[i0] + f*table[i1]
}

// invert is the s at which the length table reaches the target: 100 bisections, the last midpoint.
func invert(table *[samples]float32, target float32) float32 {
	lo, hi := float32(0), float32(1)
	var mid float32
	for range 100 {
		mid = (hi + lo) * 0.5
		if lerp(table, mid*29) > target {
			hi = mid
		} else {
			lo = mid
		}
	}
	return mid
}

// at is the point and the tangent of the segment d along it.
func (s *segment) at(d float32) (pos, tan Vec) {
	whole := max(0.1, s.length[samples-1])
	t := lerp(&s.param, d*(29/whole))
	for k := range pos {
		pos[k] = (((((1*s.a[k])*t)*t)*t + ((1*s.b[k])*t)*t) + (1*s.c[k])*t) + s.d[k]*1
		tan[k] = (((3*s.a[k])*t)*t + (2*s.b[k])*t) + 1*s.c[k]
	}
	return pos, tan
}

// Pose is where a body is at a distance along the route: its position, the unit tangent (zero when the curve stands still there)
// and the segment it is in. A distance before the start is the start, one past the end the end (the client's walk has no bound
// check; a body never goes there).
func (r *Route) Pose(distance float32) (pos, tangent Vec, k int) {
	if len(r.segments) == 0 {
		return Vec{}, Vec{}, 0
	}
	d := max(distance, 0)
	for k < len(r.segments)-1 && d > r.segments[k].length[samples-1] {
		d -= r.segments[k].length[samples-1]
		k++
	}
	pos, tan := r.segments[k].at(min(d, r.segments[k].length[samples-1]))
	if sq := (tan[1]*tan[1] + tan[0]*tan[0]) + tan[2]*tan[2]; sq > 1.1754944e-36 {
		scale := float32(1 / math.Sqrt(float64(sq)))
		for i := range tan {
			tan[i] *= scale
		}
		return pos, tan, k
	}
	return pos, Vec{}, k
}

// Up is the up vector at a distance: the up vectors of the segment's two waypoints blended by how far into the segment the body is.
func (r *Route) Up(distance float32) Vec {
	if len(r.segments) == 0 {
		return Vec{0, 1, 0}
	}
	d := max(distance, 0)
	k := 0
	for k < len(r.segments)-1 && d > r.segments[k].length[samples-1] {
		d -= r.segments[k].length[samples-1]
		k++
	}
	f := d / max(r.segments[k].length[samples-1], 0.1)
	f = min(max(f, 0), 1)
	var up Vec
	for i := range up {
		up[i] = r.ups[k][i]*(1-f) + r.ups[min(k+1, len(r.ups)-1)][i]*f
	}
	return normalize(up, Vec{0, 1, 0})
}

func normalize(v, fallback Vec) Vec {
	sq := v[0]*v[0] + v[1]*v[1] + v[2]*v[2]
	if !(sq > 1.1754944e-36) {
		return fallback
	}
	scale := float32(1 / math.Sqrt(float64(sq)))
	return Vec{v[0] * scale, v[1] * scale, v[2] * scale}
}

// Heading is the yaw in degrees of a direction on the ground, 0 along +z and 90 along +x; Pitch the climb in degrees.
func Heading(direction Vec) float64 {
	return math.Atan2(float64(direction[0]), float64(direction[2])) * 180 / math.Pi
}

// Pitch is the angle of a unit direction above the ground plane, in degrees.
func Pitch(direction Vec) float64 {
	return math.Asin(float64(min(max(direction[1], -1), 1))) * 180 / math.Pi
}
