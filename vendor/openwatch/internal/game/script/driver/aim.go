// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "math"

// The AI aim modes of the engage states (STUStatescriptStateAimRotate and its subclasses AimLead and AimBallistic)
// are server-side targeting behaviours (Rotate, Lead, and Ballistic).
// This file ports their arithmetic in the client's float32: every product and sum is rounded to float32 where the listing
// rounds it (an explicit float32 conversion, which also keeps Go from fusing a multiply and an add), every squared length is
// summed (x*x + y*y) + z*z as the listing sums it (vhaddps, then vaddss of the swapped half). The libm calls (atan2f, asinf,
// sincosf, named by their NIDs in the 's import table) are the float64 functions rounded to float32, which can
// differ from the console's libm in the last bit.

// AimVec is a direction or a point of the AI aim in the client's float32: x, y (up), z; a direction's yaw is atan2(x, z) and
// its pitch asin(-y), so a negative pitch is upward.
type AimVec [3]float32

// The aim's constants, read from the: the unit-length tolerance of the turn, pi.
const (
	aimUnitTolerance = float32(0.008)
	aimPi            = float32(math.Pi)
)

// sumSquares is (x*x + y*y) + z*z, rounded as the client rounds it.
func sumSquares(v AimVec) float32 {
	return float32(float32(v[0]*v[0])+float32(v[1]*v[1])) + float32(v[2]*v[2])
}

func abs32(x float32) float32 { return float32(math.Abs(float64(x))) }

func sinf(x float32) float32 { return float32(math.Sin(float64(x))) }
func cosf(x float32) float32 { return float32(math.Cos(float64(x))) }

// zeroOrNaN is what the listing's vucomiss/sete against 0 takes as zero: equal, or unordered.
func zeroOrNaN(x float32) bool { return x == 0 || x != x }

// aimYaw is a direction's yaw as the turn reads it: atan2f(x, z), and 0 without the call when x and z are both 0
func aimYaw(d AimVec) float32 {
	if zeroOrNaN(d[0]) && zeroOrNaN(d[2]) {
		return 0
	}
	return float32(math.Atan2(float64(d[0]), float64(d[2])))
}

// aimPitch is a direction's pitch as the turn reads it: asinf of -y clamped by vminss with 1, then vmaxss with -1, so a NaN
// takes 1.
func aimPitch(d AimVec) float32 {
	x := -d[1]
	if !(x < 1) {
		x = 1
	}
	if !(x > -1) {
		x = -1
	}
	return float32(math.Asin(float64(x)))
}

// AimForward is the direction of a yaw and a pitch, the 's (sincosf of the pitch, then of the yaw, on
// the forward (0, 0, 1) and the up (0, 1, 0)): (cos p * sin y, -sin p, cos p * cos y).
func AimForward(yaw, pitch float32) AimVec {
	cp, sp, cy, sy := cosf(pitch), sinf(pitch), cosf(yaw), sinf(yaw)
	return AimVec{float32(cp * sy), -sp, float32(cp * cy)}
}

// AimTurn is the aim direction after one frame of turning from cur toward want: the 's turn as the
// AimRotate update calls it (snap 0, the output preset to want, the rates the aim object's +0x24 and +0x28, the frame
// time dt). Step for step:
//
// - either direction not of unit length (|(x*x + y*y) + z*z - 1| >= 0.008) leaves the preset: the aim is want;
// - the yaw and pitch of each (aimYaw, aimPitch);
// - a yaw difference beyond pi (strictly) shifts both yaws once by k = pi (difference below 0) or -pi, so that it falls in
// [-pi, pi]; k is added back before the direction is rebuilt;
// - yaw and pitch step independently, each by dt times its own rate toward the wanted angle, and land on it exactly when
// the rest is shorter than the step (a NaN difference takes the wanted angle);
// - the direction of the two angles (AimForward).
//
// on says the aim is on want: both angles landed on the wanted ones this frame, or the preset was kept.
func AimTurn(cur, want AimVec, yawRate, pitchRate, dt float32) (aim AimVec, on bool) {
	if abs32(sumSquares(want)+-1) >= aimUnitTolerance || abs32(sumSquares(cur)+-1) >= aimUnitTolerance {
		return want, true
	}
	yawC, pitchC := aimYaw(cur), aimPitch(cur)
	yawW, pitchW := aimYaw(want), aimPitch(want)
	stepY := dt * yawRate
	dY := yawW - yawC
	var k float32
	if abs32(dY) > aimPi {
		k = -aimPi
		if dY < 0 {
			k = aimPi
		}
		yawC -= k
		yawW = k + yawW
		dY = yawW - yawC
	}
	stepP := dt * pitchRate
	dP := pitchW - pitchC
	yaw, pitch, on := yawW, pitchW, true
	if abs32(dY) >= stepY {
		yaw, on = sign32(dY)*stepY+yawC, false
	}
	if abs32(dP) >= stepP {
		pitch, on = sign32(dP)*stepP+pitchC, false
	}
	return AimForward(yaw+k, pitch), on
}

// aimTiny is 1.17549435e-36, below which a squared length counts as none.
const aimTiny = float32(1.17549435e-36)

// aimLength is the client's length of a squared length q: 0 when q is not above aimTiny, else one Newton step on the
// reciprocal square root, ((r*q)*0.5) * (3 - (r*r)*q). The console's r is the hardware's
// ; here it is the exact 1/sqrt(q) in float32, so the length can differ from the client's in its last bits.
func aimLength(q float32) float32 {
	if !(q > aimTiny) {
		return 0
	}
	r := float32(1 / math.Sqrt(float64(q)))
	return float32(float32(r*q)*0.5) * float32(3-float32(float32(r*r)*q))
}

// aimSub is a - b by component.
func aimSub(a, b AimVec) AimVec { return AimVec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }

// AimToward is the unit direction from the muzzle e toward the aim point t, as the AimRotate update makes its wanted
// direction: false when the squared length of t - e is below aimTiny (the aim is then kept), else
// t - e times n = (0.5*r) * (3 - (r*r)*q), r the reciprocal square root (as aimLength, the exact one).
func AimToward(e, t AimVec) (AimVec, bool) {
	w := aimSub(t, e)
	q := sumSquares(w)
	if q < aimTiny {
		return AimVec{}, false
	}
	r := float32(1 / math.Sqrt(float64(q)))
	n := float32(float32(0.5*r) * float32(3-float32(float32(r*r)*q)))
	return AimVec{float32(n * w[0]), float32(n * w[1]), float32(n * w[2])}, true
}

// AimLeadDefaultSpeed is the projectile speed of the lead when the weapon graph's variable is absent.
const AimLeadDefaultSpeed = float32(10000)

// AimLeadPoint is the point the AimLead update aims at, the 's: p the target's
// point, e the muzzle, v the target's velocity already scaled by the lead multiplier (and its y dropped where the state says
// so), s the projectile speed. Instruction for instruction, the odd terms as the listing has them (confirmed by its bytes):
//
//	d = L(|p - e|^2) v = L(|v|^2) vd = v * d (|V|*|D|, not D.V)
//	a = v*v - s*s dis = vd - (d*d) * a (vd not squared)
//	dis < 0 or NaN: no point b = vd * -2 r = L(dis)
//	t = (b - r) / a (the denominator a, not 2a; no test that t is positive)
//	t not finite: no point; else the point t*v + p.
//
// With no point the client keeps its aim (both the aim and the wanted direction take the current one) and does not turn
// that frame.
func AimLeadPoint(p, e, v AimVec, s float32) (AimVec, bool) {
	d := aimLength(sumSquares(aimSub(p, e)))
	vl := aimLength(sumSquares(v))
	vd := vl * d
	a := float32(vl*vl) - float32(s*s)
	dis := vd - float32(float32(d*d)*a)
	if !(dis >= 0) {
		return AimVec{}, false
	}
	b := vd * -2
	t := (b - aimLength(dis)) / a
	if math.IsInf(float64(t), 0) || t != t {
		return AimVec{}, false
	}
	return AimVec{float32(t*v[0]) + p[0], float32(t*v[1]) + p[1], float32(t*v[2]) + p[2]}, true
}

// sign32 is the turn's step direction: 1 when 0 < d (vcmpltss 0, d), else -1.
func sign32(d float32) float32 {
	if 0 < d {
		return 1
	}
	return -1
}
