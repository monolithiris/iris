// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package vec is the float64 vector maths of the game code (combat, mover, props, driver). The Havok ports in
// contacts keep their own float32 helpers, whose operation order and rounding are deliberate.
package vec

import "math"

// V3 is a point or direction. It is an alias, so the packages' own [3]float64 types stay assignment-compatible.
type V3 = [3]float64

// Dot is a.b, summed left to right.
func Dot(a, b V3) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

// Sub is a - b.
func Sub(a, b V3) V3 { return V3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

// Cross is a x b, right-handed.
func Cross(a, b V3) V3 {
	return V3{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

// Length is the Euclidean length of v.
func Length(v V3) float64 { return math.Sqrt(Dot(v, v)) }

// Normalize is v divided by its length. A zero vector gives NaN lanes and an infinite one NaN, as the division does.
func Normalize(v V3) V3 {
	n := Length(v)
	return V3{v[0] / n, v[1] / n, v[2] / n}
}
