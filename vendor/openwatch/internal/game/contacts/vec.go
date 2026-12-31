// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package contacts is the physics engine's part of the character's move, as the PC 1.74 client (build
// 104319; addresses at image base) computes it.
//
// The client's mover asks its physics engine to move the capsule. The engine does not push the
// capsule out of the world itself: it keeps contacts between the capsule and the world's shapes (the map's
// triangle mesh, its convex polytopes, the props), each contact keeps manifolds (a normal and up to four points
// with their separation), and the character's solver turns each manifold into a plane. This package is that
// engine part, in float32 as the client computes it:
//
// - gjk: the distance between two convex point sets (simplex solvers,
// , witness points), with the cache it is warm started from.
// - CapsuleTriangle: a manifold of the capsule against one triangle of a mesh: one sided, a skin
// of 0.01 m on the triangle, speculative within that skin, the triangle's neighbours used to skip its inner
// edges. CapsuleHull against a convex polytope, CapsuleCapsule,
// CapsuleSphere, ConvexManifold the pair dispatch with the bodies' frames.
// - ClusterManifolds / ReducePoints: a mesh contact's manifolds from its triangles' (
// ); TriangleBox: the BVH query's triangle test.
// - ShapeCast: the sweep when the engine moves a body.
// - StaticShape / StaticWorld: the map's shapes with their broadphase fat AABBs; MeshContact, ConvexContact: the
// character's contacts; CharacterBody: the character's move.
//
// Every value is a float32; each operation rounds to float32 the way the SSE code rounds it. The CPU's rcpps and
// rsqrtps estimates are not reproducible across CPUs; recipEstimate and rsqrtEstimate stand for them (the
// correctly rounded value; the client's Newton step follows either way). Products that feed a sum are wrapped in
// float32() so the compiler never fuses them: a fused multiply-add would round differently from the engine.
package contacts

import (
	"math"
)

// Constants of the engine.
const (
	fltMax  = math.MaxFloat32
	tiny    = 1.1754943508222875e-35 // xmmword_7FF78B585E10: the engine's "not zero" for squared lengths
	epsilon = 1.1920928955078125e-07
)

// V3 is three float32 lanes.
type V3 [3]float32

// Quat is a quaternion (x, y, z, w).
type Quat [4]float32

// Identity is the identity rotation.
var Identity = Quat{0, 0, 0, 1}

// V3Of rounds three lanes to float32.
func V3Of(x, y, z float64) V3 { return V3{float32(x), float32(y), float32(z)} }

func add(a, b V3) V3 { return V3{a[0] + b[0], a[1] + b[1], a[2] + b[2]} }
func sub(a, b V3) V3 { return V3{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func scale(a V3, s float32) V3 {
	return V3{float32(a[0] * s), float32(a[1] * s), float32(a[2] * s)}
}
func neg(a V3) V3 { return V3{-a[0], -a[1], -a[2]} }

// dot is (x + y) + z of the lane products, as the shufps 99h / 55h pattern sums them.
func dot(a, b V3) float32 {
	x, y, z := float32(a[0]*b[0]), float32(a[1]*b[1]), float32(a[2]*b[2])
	return float32(x+y) + z
}

// dotYX is (y + x) + z of the lane products: the shufps 55h / 00h / AAh order.
func dotYX(a, b V3) float32 {
	x, y, z := float32(a[0]*b[0]), float32(a[1]*b[1]), float32(a[2]*b[2])
	return float32(y+x) + z
}

// cross is q x p, as shufps(shufps(p) * q - shufps(q) * p) computes it.
func cross(q, p V3) V3 {
	a0, a1, a2 := float32(q[1]*p[2]), float32(q[2]*p[0]), float32(q[0]*p[1])
	a3, a4, a5 := float32(q[2]*p[1]), float32(q[0]*p[2]), float32(q[1]*p[0])
	return V3{a0 - a3, a1 - a4, a2 - a5}
}

// maxps is the first operand when it is greater, else the second (a NaN gives the second). It stands for the SIMD
// instruction and is deliberately not the builtin max, which returns NaN and orders -0 below +0.
func maxps(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

// minps is the first operand when it is smaller, else the second, like the SIMD instruction; not the builtin min (see maxps).
func minps(a, b float32) float32 {
	if a < b {
		return a
	}
	return b
}

// recipEstimate is rcpps, the CPU's estimate (the client refines it with one Newton step).
func recipEstimate(x float32) float32 { return hwRecip(x) }

// rsqrtEstimate is rsqrtps, the CPU's estimate (refined with one Newton step by the client).
func rsqrtEstimate(x float32) float32 { return hwRsqrt(x) }

// rsqrt is r + r * (0.5 - (x * 0.5) * (r * r)): the engine's normalising reciprocal square root.
func rsqrt(x float32) float32 {
	r := rsqrtEstimate(x)
	t := float32(float32(x*0.5) * float32(r*r))
	return float32(float32(float32(0.5-t)*r) + r)
}

func normalize(a V3) V3 { return scale(a, rsqrt(dot(a, a))) }

// rotate is v turned by the quaternion q = (x, y, z, w): v + 2 q x (w v + q x v).
func rotate(q Quat, v V3) V3 {
	qv := V3{q[0], q[1], q[2]}
	t := add(scale(v, q[3]), cross(qv, v))
	c := cross(qv, t)
	return add(add(c, c), v)
}

// unrotate is v turned back by q (by its conjugate): v + 2 (w v + v x q) x q, bit for bit the same as turning by
// (-x, -y, -z, w).
func unrotate(q Quat, v V3) V3 {
	qv := V3{q[0], q[1], q[2]}
	t := add(scale(v, q[3]), cross(v, qv))
	c := cross(t, qv)
	return add(add(c, c), v)
}

// Rotate is v turned by q.
func Rotate(q Quat, v V3) V3 { return rotate(q, v) }

// Unrotate is v turned back by q.
func Unrotate(q Quat, v V3) V3 { return unrotate(q, v) }

// columns is the rotation matrix of q as the engine builds it from the quaternion.
func columns(q Quat) [3]V3 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	x2, y2, z2 := x+x, y+y, z+z
	xx, yy, zz := float32(x2*x), float32(y2*y), float32(z2*z)
	zx, yx, zy := float32(z2*x), float32(y2*x), float32(z2*y)
	yw, zw, xw := float32(y2*w), float32(z2*w), float32(x2*w)
	return [3]V3{
		{float32(1.0-yy) - zz, zw + yx, zx - yw},
		{yx - zw, float32(1.0-xx) - zz, xw + zy},
		{yw + zx, zy - xw, float32(1.0-xx) - yy},
	}
}

// Frame is a body frame's matrix: the rotation's columns and the translation. The identity rotation is flagged,
// since the engine's transform then rounds differently (times 1 and plus a signed 0 are exact, only + t rounds).
type Frame struct {
	C        [3]V3
	T        V3
	identity bool
}

// Matrix is a body frame's matrix; the identity rotation (exactly (+0, +0, +0, 1)) takes the exact path.
func Matrix(translation V3, rotation Quat) Frame {
	if isIdentity(rotation) {
		return Frame{C: [3]V3{{1, 0, 0}, {0, 1, 0}, {0, 0, 1}}, T: translation, identity: true}
	}
	return Frame{C: columns(rotation), T: translation}
}

func isIdentity(q Quat) bool {
	return math.Float64bits(float64(q[0])) == 0 && math.Float64bits(float64(q[1])) == 0 &&
		math.Float64bits(float64(q[2])) == 0 && math.Float64bits(float64(q[3])) == math.Float64bits(1)
}

// IdentityFrame is the matrix of no move.
func IdentityFrame() Frame { return Matrix(V3{}, Identity) }

// transform is (x c0 + y c1) + z c2 + t, the engine's matrix transform of a point.
func transform(p V3, f Frame) V3 {
	x, y, z := p[0], p[1], p[2]
	t := f.T
	if f.identity {
		fx, fy, fz := float64(x), float64(y), float64(z)
		return V3{
			float32(((fx + fy*0.0) + fz*0.0) + float64(t[0])),
			float32(((fx*0.0 + fy) + fz*0.0) + float64(t[1])),
			float32(((fx*0.0 + fy*0.0) + fz) + float64(t[2])),
		}
	}
	c0, c1, c2 := f.C[0], f.C[1], f.C[2]
	return V3{
		float32(float32(float32(x*c0[0])+float32(y*c1[0]))+float32(z*c2[0])) + t[0],
		float32(float32(float32(x*c0[1])+float32(y*c1[1]))+float32(z*c2[1])) + t[1],
		float32(float32(float32(x*c0[2])+float32(y*c1[2]))+float32(z*c2[2])) + t[2],
	}
}

// identityPoint is a point through the identity transform the way the engine multiplies it ((x 1 + y 0) + z 0 + 0
// per lane): for finite lanes that is x + 0 (a -0.0 becomes +0.0), checked bit for bit against the client.
func identityPoint(p V3) V3 {
	x, y, z := p[0], p[1], p[2]
	if -fltMax <= x && x <= fltMax && -fltMax <= y && y <= fltMax && -fltMax <= z && z <= fltMax {
		return V3{plusZero(x), plusZero(y), plusZero(z)}
	}
	return V3{
		float32(float64(float32(float32(x*1.0)+float32(y*0.0))+float32(z*0.0)) + 0.0),
		float32(float64(float32(float32(x*0.0)+float32(y*1.0))+float32(z*0.0)) + 0.0),
		float32(float64(float32(float32(x*0.0)+float32(y*0.0))+float32(z*1.0)) + 0.0),
	}
}

func plusZero(x float32) float32 {
	if x == 0 {
		return 0
	}
	return x
}

// absVec is maxps(0 - a, a) per lane.
func absVec(a V3) V3 {
	return V3{maxps(zeroMinus(a[0]), a[0]), maxps(zeroMinus(a[1]), a[1]), maxps(zeroMinus(a[2]), a[2])}
}

// zeroMinus is 0 - x, which is +0 for both zeros (the compiler must not turn it into -x).
func zeroMinus(x float32) float32 {
	if x == 0 {
		return 0
	}
	return -x
}

// BodyTurn is a placed body's rotation as the client's physics world keeps it: the quaternion times the rsqrtps estimate
// of its squared length, refined once as e + e (0.5 - (0.5 n) (e e)) (when a body is made; and,
// which set a body's frame, do the same). The squared length sums (z z + w w) + (x x + y y). A placement's quaternion is
// often one ulp long, so the kept one is an ulp shorter in some lanes, and a sweep's cast fractions follow. After
// glorp-doom's, on the CPU's own estimate (hwRsqrt) where it read a Zen table.
func BodyTurn(q Quat) Quat {
	n := float32(float32(float32(q[2]*q[2])+float32(q[3]*q[3])) + float32(float32(q[0]*q[0])+float32(q[1]*q[1])))
	if n == 0 { // no rotation to scale (the client's would turn NaN)
		return q
	}
	e := hwRsqrt(n)
	k := float32(float32(float32(0.5-float32(float32(0.5*n)*float32(e*e)))*e) + e)
	return Quat{float32(k * q[0]), float32(k * q[1]), float32(k * q[2]), float32(k * q[3])}
}
