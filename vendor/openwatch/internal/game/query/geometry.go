// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"math"

	"openwatch/internal/game/contacts"
)

// tiny is the length below which a vector has no direction.
const tiny = 1e-9

const (
	degree = math.Pi / 180 // one degree in radians, rounded once
	perRad = 180 / math.Pi // degrees per radian, rounded once
)

// root32 is the client's square root: 0 at or below 1.1754944e-36, else x * ((3 - x*y*y) * (y*0.5))
// with y the CPU's; another make can round its table differently).
func root32(x float32) float32 {
	if !(x > math.Float32frombits(0x03C80000)) {
		return 0
	}
	y := contacts.RsqrtEstimate(x)
	return float32(x * float32(float32(3-float32(x*float32(y*y)))*float32(y*0.5)))
}

// larger is b when it is greater than a, else a.
func larger(a, b float64) float64 {
	if b > a {
		return b
	}
	return a
}

// smaller is b when it is less than a, else a.
func smaller(a, b float64) float64 {
	if b < a {
		return b
	}
	return a
}

// aim is the unit vector a command looks along: forward is (sin yaw, 0, cos yaw), the pitch is positive looking down;
// both angles in the commands' s16 units.
func aim(yaw, pitch float64) [3]float64 {
	sy, cy := math.Sincos(yaw * 2 * math.Pi / s16Turn)
	sp, cp := math.Sincos(pitch * 2 * math.Pi / s16Turn)
	return [3]float64{float64(sy * cp), -sp, float64(cy * cp)}
}

// direction is the unit vector of a yaw and an elevation in degrees (up positive).
func direction(yawDegrees, upDegrees float64) [3]float64 {
	sy, cy := math.Sincos(yawDegrees * degree)
	sp, cp := math.Sincos(upDegrees * degree)
	return [3]float64{float64(sy * cp), sp, float64(cy * cp)}
}

// turn is a vector given in an entity's frame (x right, y up, z forward) turned to the world by the entity's yaw (s16
// units).
func turn(v [3]float64, yaw float64) [3]float64 {
	s, c := math.Sincos(yaw * 2 * math.Pi / s16Turn)
	return [3]float64{float64(v[0]*c) + float64(v[2]*s), v[1], float64(v[2]*c) - float64(v[0]*s)}
}

func dot(a, b [3]float64) float64 {
	return float64(a[0]*b[0]) + float64(a[1]*b[1]) + float64(a[2]*b[2])
}

func sub(a, b [3]float64) [3]float64 { return [3]float64{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

func add(a, b [3]float64) [3]float64 { return [3]float64{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }

// along is origin + v t.
func along(origin, v [3]float64, t float64) [3]float64 {
	return [3]float64{origin[0] + float64(v[0]*t), origin[1] + float64(v[1]*t), origin[2] + float64(v[2]*t)}
}

func length(v [3]float64) float64 { return math.Sqrt(dot(v, v)) }

// normal is v scaled to length 1; (0, 0, 1) for a vector too short to have a direction.
func normal(v [3]float64) [3]float64 {
	size := length(v)
	if size <= tiny {
		return [3]float64{0, 0, 1}
	}
	return [3]float64{v[0] / size, v[1] / size, v[2] / size}
}

// angle is the angle between two unit vectors in degrees.
func angle(a, b [3]float64) float64 {
	return math.Acos(larger(-1, smaller(1, dot(a, b)))) * perRad
}

// closest is the point of the segment a-b nearest to p.
func closest(p, a, b [3]float64) [3]float64 {
	ab, ap := sub(b, a), sub(p, a)
	size := dot(ab, ab)
	t := 0.0
	if !(size <= tiny) {
		t = larger(0, smaller(1, dot(ap, ab)/size))
	}
	return along(a, ab, t)
}

// SegmentGap is the least distance between the segments a0-b0 and a1-b1.
func SegmentGap(a0, b0, a1, b1 [3]float64) float64 {
	p0, p1 := closestPair(a0, b0, a1, b1)
	return length(sub(p0, p1))
}

// closestPair is the point of the segment a0-b0 and the point of the segment a1-b1 that are nearest each other.
func closestPair(a0, b0, a1, b1 [3]float64) ([3]float64, [3]float64) {
	d0, d1, r := sub(b0, a0), sub(b1, a1), sub(a0, a1)
	a, e, f := dot(d0, d0), dot(d1, d1), dot(d1, r)
	var s, t float64
	switch {
	case a <= tiny && e <= tiny:
		return a0, a1
	case a <= tiny:
		t = larger(0, smaller(1, f/e))
	default:
		c := dot(d0, r)
		if e <= tiny {
			s = larger(0, smaller(1, -c/a))
		} else {
			b := dot(d0, d1)
			if denom := a*e - b*b; denom > tiny {
				s = larger(0, smaller(1, (b*f-c*e)/denom))
			}
			t = (b*s + f) / e
			switch {
			case t < 0:
				t, s = 0, larger(0, smaller(1, -c/a))
			case t > 1:
				t, s = 1, larger(0, smaller(1, (b-c)/a))
			}
		}
	}
	return along(a0, d0, s), along(a1, d1, t)
}
