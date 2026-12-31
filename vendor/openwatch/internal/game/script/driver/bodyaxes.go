// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"

	"openwatch/internal/game/clientmath"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/script/expr"
)

// The rows of a body's transform as the client builds them from its movement state's angles (s16 units of 1/65536 turn,
// yaw +0x10, tilt +0x12, roll +0x14), in float32 and in the client's order, so that the axis evaluators ('s matrix:
// left row 0, up row 1, forward row 2) answer to the bit what the client's do:
// - scales each angle by 2 pi / 65536 (0x38C90FDB) and builds the row matrix from sinf/cosf (
//) of the three: row 0 (sc sb sa + cc ca, sc cb, sc sb ca - cc sa), row 1 (cc sb sa - sc ca, cc cb,
// cc sb ca + sc sa), row 2 (cb sa, -sb, cb ca) for yaw a, tilt b, roll c;
// - turns the matrix into the quaternion of the largest of its trace and diagonal, normalised by (rsqrtps
// refined as (3 - r r d)(0.5 r), the CPU's estimate: contacts.RsqrtEstimate);
// - builds forward and up from that quaternion ((0, 0, 1) and (0, 1, 0) plus the
// doubled products) and the left row as up x forward.
// The plain sin/cos of the yaw differs from this in the last bits: facing -90 degrees the client's left axis x is -2^-23
// (0xB4000000, the quaternion's y rounded up to 0x3F3504F4 by the normalisation), cos(yaw) is -4.37e-8, and Mei's Ice Wall
// press and confirm (0x622 n71, #3192) rolled back at every confirmation over it (p110_pingrb).

// clientRows is the left, up and forward rows of a body turned by the angles (s16 units).
func clientRows(yaw, tilt, roll int16) (left, up, forward [3]float32) {
	q := clientQuat(yaw, tilt, roll)
	forward, up = bcRows(q[0], q[1], q[2], q[3])
	left = [3]float32{up[1]*forward[2] - up[2]*forward[1], up[2]*forward[0] - up[0]*forward[2], up[0]*forward[1] - up[1]*forward[0]}
	return left, up, forward
}

// viewTurn is, the view direction (STUConfigVarGetEntityFacingVector): v = (0, sinf(-p), cosf(-p)) for the pitch word p times the unit,
// turned by the rotation q (x, y, z, w) lane by lane in float32: t = (v.zxy q.yzx - v.yzx q.zxy) + w v, then
// (t.zxy q.yzx - t.yzx q.zxy) * 2 + v.
func viewTurn(q [4]float32, pitch int16) [3]float32 {
	p := -(float32(pitch) * float32(9.5873799e-5))
	v := [3]float32{0, clientmath.Sinf(p), clientmath.Cosf(p)}
	cross := func(a [3]float32) [3]float32 { // a.zxy * q.yzx - a.yzx * q.zxy, each product rounded (no fused multiply-add)
		return [3]float32{float32(a[2]*q[1]) - float32(a[1]*q[2]), float32(a[0]*q[2]) - float32(a[2]*q[0]), float32(a[1]*q[0]) - float32(a[0]*q[1])}
	}
	c := cross(v)
	t := [3]float32{c[0] + float32(q[3]*v[0]), c[1] + float32(q[3]*v[1]), c[2] + float32(q[3]*v[2])}
	c = cross(t)
	return [3]float32{float32(c[0]*2) + v[0], float32(c[1]*2) + v[1], float32(c[2]*2) + v[2]}
}

// clientQuat is the rotation quaternion (x, y, z, w) of a body turned by the angles (s16 units): 's row matrix
// through and.
func clientQuat(yaw, tilt, roll int16) [4]float32 {
	const unit = float32(9.5873799e-5) // 0x38C90FDB
	a, b, c := float32(yaw)*unit, float32(tilt)*unit, float32(roll)*unit
	sinf := func(x float32) float32 { return float32(math.Sin(float64(x))) }
	cosf := func(x float32) float32 { return float32(math.Cos(float64(x))) }
	sa, ca, sb, cb, sc, cc := sinf(a), cosf(a), sinf(b), cosf(b), sinf(c), cosf(c)
	scsb, ccsb := sc*sb, cc*sb
	var m [3][3]float32
	m[0] = [3]float32{scsb*sa + cc*ca, sc * cb, scsb*ca - cc*sa}
	m[1] = [3]float32{ccsb*sa - sc*ca, cc * cb, ccsb*ca + sc*sa}
	m[2] = [3]float32{cb * sa, -sb, cb * ca}
	return matrixQuat(m)
}

// bcRows is lane by lane: q (x, y, z, w), d = q + q; forward and up are the doubled products with their signs
// flipped by xor masks, added to (0, 0, 1) and (0, 1, 0).
func bcRows(x, y, z, w float32) (forward, up [3]float32) {
	q := [4]float32{x, y, z, w}
	d := [4]float32{x + x, y + y, z + z, w + w}
	sh := func(dst, src [4]float32, imm int) [4]float32 {
		return [4]float32{dst[imm&3], dst[(imm>>2)&3], src[(imm>>4)&3], src[(imm>>6)&3]}
	}
	mul := func(a, b [4]float32) [4]float32 {
		return [4]float32{a[0] * b[0], a[1] * b[1], a[2] * b[2], a[3] * b[3]}
	}
	sub := func(a, b [4]float32) [4]float32 {
		return [4]float32{a[0] - b[0], a[1] - b[1], a[2] - b[2], a[3] - b[3]}
	}
	neg := func(a [4]float32, lane int) [4]float32 { a[lane] = -a[lane]; return a }
	x5 := mul(sh(q, q, 0x41), sh(d, d, 0xa5))
	x3 := mul(sh(q, q, 0xfe), sh(d, d, 0x1a))
	x4 := mul(sh(q, q, 0), sh(d, d, 0))
	x0 := neg(sh(x3, x3, 0x31), 2)
	x2 := sh(x5, x4, 0xd)
	x2 = neg(sh(x2, x2, 0x18), 1)
	x2 = sub(x2, x0)
	y3 := neg(sh(x3, x5, 0xe), 0)
	y0 := neg(sh(x5, x4, 0xe), 2)
	y0 = sub(y0, y3)
	return [3]float32{y0[0], y0[1], y0[2] + 1}, [3]float32{x2[0], x2[1] + 1, x2[2]}
}

// matrixQuat is then: the quaternion (x, y, z, w) of a row matrix.
func matrixQuat(m [3][3]float32) [4]float32 {
	var q [4]float32
	if t := m[1][1] + m[0][0] + m[2][2] + 1; t >= 1 {
		q = [4]float32{m[1][2] - m[2][1], m[2][0] - m[0][2], m[0][1] - m[1][0], t}
	} else if m[0][0] > m[1][1] && m[0][0] > m[2][2] {
		q = [4]float32{m[0][0] - m[1][1] - m[2][2] + 1, m[1][0] + m[0][1], m[0][2] + m[2][0], m[1][2] - m[2][1]}
	} else if m[1][1] > m[2][2] {
		q = [4]float32{m[1][0] + m[0][1], m[1][1] - m[2][2] - m[0][0] + 1, m[2][1] + m[1][2], m[2][0] - m[0][2]}
	} else {
		q = [4]float32{m[0][2] + m[2][0], m[2][1] + m[1][2], m[2][2] - m[0][0] - m[1][1] + 1, m[0][1] - m[1][0]}
	}
	// : below 0x03C80000 (the scalar sum) the identity; else haddps twice, rsqrtps, one Newton step
	if q[0]*q[0]+q[1]*q[1]+q[2]*q[2]+q[3]*q[3] < math.Float32frombits(0x03C80000) {
		return [4]float32{0, 0, 0, 1}
	}
	p := [4]float32{q[0] * q[0], q[1] * q[1], q[2] * q[2], q[3] * q[3]}
	d := (p[0] + p[1]) + (p[2] + p[3])
	r := contacts.RsqrtEstimate(d)
	s := (3 - r*r*d) * (0.5 * r)
	return [4]float32{s * q[0], s * q[1], s * q[2], s * q[3]}
}

// clientAxis is the left or forward axis of a body that faces the yaw (s16 units), upright.
func clientAxis(class string, yaw int16) expr.Vec3 {
	left, _, forward := clientRows(yaw, 0, 0)
	v := left
	if class == forwardAxis {
		v = forward
	}
	return expr.Vec3{X: float64(v[0]), Y: float64(v[1]), Z: float64(v[2])}
}
