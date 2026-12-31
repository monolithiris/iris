// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package placement

import (
	"math"

	"openwatch/internal/game/contacts"
)

// The vectors of the ValidatePlacement search. The client works in float32 and a verdict can hang on the last bit, so each product and
// each sum below is converted to float32 by itself: without the conversion the compiler may fuse a product into the sum that takes it.

// The search's constants, by their bits, so that no decimal text rounds them.
var (
	zeroLength2  = math.Float32frombits(0x03C80000) // about 1.1754944e-36 (0x25e1860): a squared length under it is no length
	parallelRoom = math.Float32frombits(0x35A00000) // about 1.1920929e-6 (0x2656988): directions whose |dot| is this near 1 are parallel
	tinySpacing  = math.Float32frombits(0x34000000) // about 1.1920929e-7: a spacing up to it is none
	perDegree    = math.Float32frombits(0x3C8EFA35) // about 0.017453292: radians in a degree
	sideStretch  = math.Float32frombits(0x3F866666) // about 1.05: how far the side rays go, in lengths of the centre ray's way to its hit
	surfaceLift  = math.Float32frombits(0x3D4CCCCD) // about 0.05 m: the gap from the surface to the body's capsule and to the end of the sight line
	snapReach    = math.Float32frombits(0x3E19999A) // about 0.15 m: the length of the snap ray
)

func add(v, w Vec) Vec {
	return Vec{float32(v[0] + w[0]), float32(v[1] + w[1]), float32(v[2] + w[2])}
}

func sub(v, w Vec) Vec {
	return Vec{float32(v[0] - w[0]), float32(v[1] - w[1]), float32(v[2] - w[2])}
}

func scale(v Vec, s float32) Vec {
	return Vec{float32(v[0] * s), float32(v[1] * s), float32(v[2] * s)}
}

// madd is s times v, plus w.
func madd(s float32, v, w Vec) Vec { return add(scale(v, s), w) }

// dot adds the z product last, to the sum of the y and the x product: the client's order, which the last bit shows.
func dot(v, w Vec) float32 {
	x, y, z := float32(v[0]*w[0]), float32(v[1]*w[1]), float32(v[2]*w[2])
	return float32(float32(y+x) + z)
}

// cross is a x b, right-handed.
func cross(a, b Vec) Vec {
	lane := func(i, j int) float32 { return float32(float32(a[i]*b[j]) - float32(a[j]*b[i])) }
	return Vec{lane(1, 2), lane(2, 0), lane(0, 1)}
}

func isZero(v Vec) bool { return dot(v, v) < zeroLength2 }

// normalise takes the CPU's estimate of the reciprocal root through one Newton step, as the client does, so it is not the correctly
// rounded quotient. The zero vector gives NaN: ask isZero first.
func normalise(v Vec) Vec {
	s := dot(v, v)
	y := contacts.RsqrtEstimate(s)
	rest := float32(3 - float32(float32(y*y)*s))
	return scale(v, float32(rest*float32(y*0.5)))
}

func cosDegrees(degrees float32) float32 {
	return float32(math.Cos(float64(float32(degrees * perDegree))))
}

func abs(x float32) float32 { return float32(math.Abs(float64(x))) }

// patternBasis is the pair of axes the samples are spread along (0x16eba60), both square to the cast's direction d: the first also to the
// reference r. It fails when either has no length or the two are parallel.
func patternBasis(d, r Vec) (first, second Vec, ok bool) {
	if isZero(d) || isZero(r) {
		return Vec{}, Vec{}, false
	}
	d, r = normalise(d), normalise(r)
	if !apart(r, d) {
		return Vec{}, Vec{}, false
	}
	first = normalise(cross(r, d))
	return first, normalise(cross(d, first)), true
}

// surfaceBasis is the pair of axes in the plane of normal n (0x16ebcb0): u square to the reference r, v the part of r that lies in the
// plane. It fails as patternBasis does.
func surfaceBasis(r, n Vec) (u, v Vec, ok bool) {
	if isZero(r) || isZero(n) {
		return Vec{}, Vec{}, false
	}
	r, n = normalise(r), normalise(n)
	if !apart(r, n) {
		return Vec{}, Vec{}, false
	}
	u = normalise(cross(n, r))
	return u, normalise(cross(u, n)), true
}

// apart says two unit vectors are not parallel; a NaN counts as parallel.
func apart(v, w Vec) bool { return abs(float32(abs(dot(v, w))-1)) > parallelRoom }
