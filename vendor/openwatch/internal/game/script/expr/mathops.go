// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"math"
)

// The client's interpreter Expression_run (0x1b81210) computes with float32 SSE instructions. Here numbers are float64 values that
// hold a float32. A double has more than twice the precision, so one add, subtract, multiply, divide or root of them rounded
// with F32 has the instruction's exact bits. That holds for a single step only: each step of the client is rounded here, in
// the client's order, and one rounding at the end would be wrong.
var (
	degToRad = f32bits(0x3c8efa35)
	radToDeg = f32bits(0x42652ee1)
	invPi    = f32bits(0x3ea2f983) // 1/pi
	pi32     = f32bits(0x40490fdb)
	halfPi   = f32bits(0x3fc90fdb)
	tiny     = f32bits(0x03c80000) // 1.17549435e-36: a vector whose squares sum to less has length 0
)

// f32bits is the number of a float32's bits.
func f32bits(bits uint32) float64 { return float64(math.Float32frombits(bits)) }

// cvtt is cvttss2si: cut towards zero, with the smallest int for a NaN and for a number past 32 bits.
func cvtt(x float64) int32 {
	if math.IsNaN(x) || x < math.MinInt32 || x > math.MaxInt32 {
		return math.MinInt32
	}
	return int32(x)
}

// cvtInt is cvtdq2ps: an int as a float32.
func cvtInt(i int32) float64 { return float64(float32(i)) }

// minss is the instruction: b on a tie and when either is a NaN.
func minss(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// maxss is the instruction: b on a tie and when either is a NaN.
func maxss(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func arith(op int, a, b Value, ctx Context) Value {
	if v, ok := vectorArith(op, a, b, ctx); ok {
		return v
	}
	return scalarArith(op, Float(a), Float(b))
}

// vectorArith is the add, subtract, multiply and divide with a vector or an entity, which counts as its position. ok is false for a
// pair that no vector handler takes: add and subtract want two vectors, multiply one on either side, divide one on the left.
// The scalar handler takes that pair, and a vector is 0 to it (Variant_ToFloat).
func vectorArith(op int, a, b Value, ctx Context) (Value, bool) {
	aVec, bVec := isVecOrEntity(a), isVecOrEntity(b)
	switch {
	case (op == OpAdd || op == OpSub) && aVec && bVec:
		va, vb := positionOf(a, ctx), positionOf(b, ctx)
		if op == OpAdd {
			return vecOp(va, vb, func(x, y float64) float64 { return x + y }), true
		}
		return vecOp(va, vb, func(x, y float64) float64 { return x - y }), true
	case op == OpMul && (aVec || bVec):
		if aVec && bVec {
			return vecOp(positionOf(a, ctx), positionOf(b, ctx), func(x, y float64) float64 { return x * y }), true
		}
		if bVec {
			a, b = b, a
		}
		p, s := positionOf(a, ctx), Float(b)
		return Vec3{F32(p.X * s), F32(p.Y * s), F32(p.Z * s)}, true
	case op == OpDiv && aVec:
		p := positionOf(a, ctx)
		if bVec {
			return divideComponents(p, positionOf(b, ctx)), true
		}
		// 0x1b82bc6: the zero vector for a divisor that is a NaN or smaller than the smallest root; else divps, a real division and
		// not a product with the reciprocal
		s := Float(b)
		if !(math.Abs(s) >= tiny) {
			return Vec3{}, true
		}
		return Vec3{F32(p.X / s), F32(p.Y / s), F32(p.Z / s)}, true
	}
	return nil, false
}

// divideComponents divides by component; a component whose divisor is 0 or a NaN gives 0 (ucomiss and je at 0x1b82ab9).
func divideComponents(a, b Vec3) Vec3 {
	div := func(x, y float64) float64 {
		if y != 0 && !math.IsNaN(y) {
			return F32(x / y)
		}
		return 0
	}
	return Vec3{div(a.X, b.X), div(a.Y, b.Y), div(a.Z, b.Z)}
}

func scalarArith(op int, x, y float64) Value {
	x, y = F32(x), F32(y)
	switch op {
	case OpAdd:
		return F32(x + y)
	case OpSub:
		return F32(x - y)
	case OpMul:
		return F32(x * y)
	case OpDiv:
		if y == 0 || math.IsNaN(y) {
			return 0.0
		}
		return F32(x / y)
	case OpMod:
		// 0x1b82ce7: a less b times the quotient, which cvttss2si cuts to an int; each step in float32
		if y == 0 || math.IsNaN(y) {
			return 0.0
		}
		q := cvtInt(cvtt(F32(x / y)))
		return F32(x - F32(q*y))
	case OpPow:
		// 0x1b82dcc: powf for a base above 0 only
		if x > 0 {
			return F32(math.Pow(x, y))
		}
		return 0.0
	}
	fail("opcode")
	return nil
}

func unary(op int, a Value, ctx Context) Value {
	if v, ok := unaryOfAny(op, a, ctx); ok {
		return v
	}
	return unaryOfNumber(op, Float(a))
}

// unaryOfAny is the one-operand opcodes that look at the operand's type; ok is false for the numeric ones.
func unaryOfAny(op int, a Value, ctx Context) (Value, bool) {
	switch op {
	case OpNeg:
		if v, ok := a.(Vec3); ok {
			return Vec3{-v.X, -v.Y, -v.Z}, true
		}
		return F32(-Float(a)), true
	case OpNot:
		return !Truthy(a), true
	case OpAbs, OpMagnitude:
		if isVecOrEntity(a) {
			return length(positionOf(a, ctx)), true
		}
		return F32(math.Abs(Float(a))), true
	case OpMagnitudeXZ:
		if isVecOrEntity(a) {
			p := positionOf(a, ctx)
			return root(squares(p.X, 0, p.Z)), true
		}
		return F32(math.Abs(Float(a))), true
	case OpNormalize:
		return normalize(a, ctx), true
	case OpX, OpY, OpZ:
		v, ok := a.(Vec3)
		if e, isEntity := a.(Entity); isEntity && e.Eye { // the eye of an entity is a point
			v, ok = placeOf(e, ctx), true
		}
		if !ok {
			return 0.0, true
		}
		return [3]float64{v.X, v.Y, v.Z}[op-OpX], true
	}
	return nil, false
}

// normalize is 0x1b8464c: a vector (or entity position) over its length, (1, 0, 0) when its squares sum to under the smallest
// root or its length is not >= 0 (a NaN lane): the default 0x3241780 (0x1B8473E, 0x1B84794); any other operand is a float and
// gives its sign, 1 or -1 (a NaN is -1: comiss, jb).
func normalize(a Value, ctx Context) Value {
	if !isVecOrEntity(a) {
		if Float(a) >= 0 {
			return 1.0
		}
		return -1.0
	}
	p := positionOf(a, ctx)
	sum := squares(p.X, p.Y, p.Z)
	if !(sum >= tiny) {
		return Vec3{X: 1}
	}
	n := root(sum)
	return Vec3{F32(p.X / n), F32(p.Y / n), F32(p.Z / n)}
}

// defaultNaN is the NaN an x86 operation makes of no NaN operand (0 * Inf, Inf - Inf): sign set, quiet, no payload.
var defaultNaN = math.Float64frombits(0xFFF8000000000000)

// unaryOfNumber is the one-operand opcodes on a number: roots, angles, trigonometry and rounding.
func unaryOfNumber(op int, x float64) Value {
	x = F32(x)
	switch op {
	case OpSqrt:
		if math.IsInf(x, 1) { // the reciprocal root of +Inf is 0, times +Inf: the processor's default NaN (0xFFC00000)
			return defaultNaN
		}
		if x > 0 {
			return root(x)
		}
		return 0.0
	case OpRadians:
		return F32(x * degToRad)
	case OpDegrees:
		return F32(x * radToDeg)
	case OpSinRadians:
		return F32(math.Sin(x))
	case OpCosRadians:
		return F32(math.Cos(x))
	case OpTanRadians:
		return tanf(x)
	case OpSin:
		return F32(math.Sin(F32(x * degToRad)))
	case OpCos:
		return F32(math.Cos(F32(x * degToRad)))
	case OpTan:
		return tanf(F32(x * degToRad))
	case OpFloor, OpCeil:
		// 0x1b84dd1 and 0x1b84e27: cut to an int, then one step in 32 bits. A number past 32 bits ends near the smallest int and is
		// no error; a NaN takes the floor's step.
		cut := cvtt(x)
		if op == OpFloor && !(x >= cvtInt(cut)) {
			cut = int32(uint32(cut) - 1)
		} else if op == OpCeil && x > cvtInt(cut) {
			cut = int32(uint32(cut) + 1)
		}
		return cvtInt(cut)
	case OpRound:
		return RoundHalfAway(x)
	}
	fail("opcode")
	return nil
}

// tanf is the tangent's handler 0x1b838d3, which the form in degrees also ends in: near a pole the answer is 0, not a very large
// number.
func tanf(x float64) float64 {
	ax := math.Abs(x)
	n := cvtInt(cvtt(F32(ax * invPi)))
	if d := math.Abs(F32(F32(ax-F32(n*pi32)) - halfPi)); !(d > Epsilon) {
		return 0
	}
	return F32(math.Tan(x))
}

// atan2 is the handler 0x1b8396b: 0 when neither side reaches the epsilon (a NaN does not).
func atan2(y, x float64) float64 {
	if !(math.Abs(x) >= Epsilon) && !(math.Abs(y) >= Epsilon) {
		return 0
	}
	return F32(math.Atan2(y, x))
}

// compare is the four order tests (0x1b83305, 0x1b833cc, 0x1b83493, 0x1b8355a): the epsilon is added to or taken from one side in
// float32, ahead of the comiss.
func compare(op int, a, b float64) bool {
	a, b = F32(a), F32(b)
	switch op {
	case OpLessEqual:
		return b >= F32(a-Epsilon)
	case OpLess:
		return F32(b-Epsilon) > a
	case OpGreaterEqual:
		return F32(a+Epsilon) >= b
	}
	return a > F32(b+Epsilon)
}
