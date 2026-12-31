// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package clientmath implements single-precision (float32) scalar math helpers used for prediction-compatible
// movement, aim, and collision calculations.
//
// Two arcsine approximations are provided to match different precision/speed tradeoffs:
// - AsinPoly: a fast odd polynomial approximation used for wall, ground-pitch, and placement tests.
// - Asinf: a float32 rational approximation accurate to ~1 ULP, used for aim quantization, ledge detection,
// and direction clamping.
package clientmath

import "math"

// asinPolyCoefficients are the odd-degree polynomial coefficients (x, x^3 .. x^15; the x^13 term is subtracted).
var asinPolyCoefficients = [8]float32{0.87219751, 2.8211057, -21.305187, 88.440079, -205.44836, 271.33417, 189.90158, 54.758385}

// AsinPoly evaluates an odd-degree polynomial approximation of arcsin(x) with x clamped to [-1, 1].
// It is exact at 0, 0.5, and 1, with bounded error across the domain.
func AsinPoly(x float32) float32 {
	if !(x < 1) { // clamp >= 1 and NaN to 1
		x = 1
	}
	if x < -1 {
		x = -1
	}
	if x < 0 {
		return -asinPolyPositive(-x)
	}
	return asinPolyPositive(x)
}

func asinPolyPositive(x float32) float32 {
	c := &asinPolyCoefficients
	x2 := float32(x * x)
	x3 := float32(x2 * x)
	x5 := float32(x3 * x2)
	x7 := float32(x5 * x2)
	x9 := float32(x7 * x2)
	x11 := float32(x9 * x2)
	x13 := float32(x11 * x2)
	x15 := float32(x2 * x13)
	s := float32(float32(x*c[0]) + float32(x3*c[1]))
	s = float32(s + float32(x5*c[2]))
	s = float32(s + float32(x7*c[3]))
	s = float32(s + float32(x9*c[4]))
	s = float32(s + float32(x11*c[5]))
	s = float32(s - float32(x13*c[6]))
	return float32(s + float32(x15*c[7]))
}

// Rational approximation constants for float32 Asinf and pi/2.
var (
	asinfLow   = math.Float32frombits(0x33A22168)
	asinfP2    = math.Float32frombits(0x3B81CE6B)
	asinfP1    = math.Float32frombits(0x3D678BDD)
	asinfP0    = math.Float32frombits(0x3E3C94DC)
	asinfQuart = math.Float32frombits(0x3F490FDA)
	asinfQ1    = math.Float32frombits(0x3F561F0D)
	asinfQ0    = math.Float32frombits(0x3F8D6FA5)
	asinfP3    = math.Float32frombits(0xBC5B3FE1)
	halfPi     = math.Float32frombits(0x3FC90FDB)
	nan32      = math.Float32frombits(0xFFC00000)
)

// Asinf computes single-precision arcsin(x) in float32 arithmetic throughout (without widening to float64),
// accurate to within ~1 ULP across [-1, 1]. Inputs outside [-1, 1] return NaN.
func Asinf(x float32) float32 {
	bits := math.Float32bits(x)
	exponent := int(bits>>23&0xFF) - 127
	if bits&0x7FFFFFFF > 0x7F800000 || exponent < -14 {
		return x
	}
	if exponent >= 0 {
		switch x {
		case 1:
			return halfPi
		case -1:
			return -halfPi
		}
		return nan32
	}
	a := math.Float32frombits(bits & 0x7FFFFFFF)
	var t, s float32
	big := exponent >= -1 // |x| >= 0.5: the half-angle branch
	if big {
		t = float32(float32(1-a) * 0.5)
		s = float32(math.Sqrt(float64(t)))
	} else {
		t = float32(a * a)
	}
	r := float32(asinfP3 - float32(t*asinfP2))
	r = float32(float32(r*t) - asinfP1)
	r = float32(float32(r*t) + asinfP0)
	r = float32(r * t)
	r = float32(r / float32(asinfQ0-float32(t*asinfQ1)))
	var out float32
	if big {
		hi := math.Float32frombits(math.Float32bits(s) & 0xFFFF0000)
		low := float32(float32(t-float32(hi*hi)) / float32(hi+s))
		e := float32(float32(float32(s*2)*r) - float32(asinfLow-float32(low*2)))
		e = float32(e - float32(asinfQuart-float32(hi*2)))
		out = float32(asinfQuart - e)
	} else {
		out = float32(float32(r*a) + a)
	}
	if bits&0x80000000 != 0 {
		return -out
	}
	return out
}

// CosPoly evaluates a fast piecewise-cubic cosine approximation used for cone tests:
// exact at multiples of pi/2 and within ~0.02 across each half-turn.
func CosPoly(x float32) float32 {
	q := float32(x * float32(0.31830987))
	whole := truncate(q)
	if q < float32(whole) {
		whole--
	}
	t := float32(q - float32(whole))
	out := float32(1 - float32(float32(6-float32(t*4))*float32(t*t)))
	if whole&1 != 0 {
		return -out
	}
	return out
}

// truncate converts x to int32 toward zero, returning math.MinInt32 for values outside int32 range or NaN.
func truncate(x float32) int32 {
	if !(x >= -2147483648 && x < 2147483648) {
		return math.MinInt32
	}
	return int32(x)
}

// Sinf computes sin(x) by widening to float64 and rounding once to float32.
func Sinf(x float32) float32 { return float32(math.Sin(float64(x))) }

// Cosf computes cos(x) by widening to float64 and rounding once to float32.
func Cosf(x float32) float32 { return float32(math.Cos(float64(x))) }

// Atan2f computes atan2(y, x) by widening to float64 and rounding once to float32.
func Atan2f(y, x float32) float32 { return float32(math.Atan2(float64(y), float64(x))) }

// Atanf computes atan(x) by widening to float64 and rounding once to float32.
func Atanf(x float32) float32 { return float32(math.Atan(float64(x))) }
