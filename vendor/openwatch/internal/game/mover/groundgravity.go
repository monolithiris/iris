// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

// Ground gravity: the grounded branch of the client's gravity step. In the air the step adds gravity to the
// velocity and to the fall (tick.go); on the ground (none of the in-air flags 0x80000C at +0xD40) it does nothing unless the
// body's ground gravity accel (STUCharacterMoverComponent m_groundGravityAccelScalar, mover +0x4AC) or decel (m_groundGravityDecelScalar, +0x4B0) is over
// groundGravityMin. Then:
// 1. v = the gravity vector times dt;
// 2. v loses its part along the ground normal (the move context's +0x10), and its length then is kept (refined rsqrt);
// 3. v loses its part along the mover's up (+0xB0) and is scaled back to that length: the downhill direction, flat;
// 4. the wish direction decides the scale: a wish
// that does not point against v (dot >= groundGravityAgainst) takes the accel, one against it the decel;
// 5. the velocity (state +0x90 = mover +0xDD0) gains v times that scale; the fall (+0x1080) does not.
//
// The client's common bodies have both at 0 (the schema's initializers), so only a component that sets one (Wrecking
// Ball's ball form, graph 0x1203: accel) rolls downhill on its own.
const (
	groundGravityMin     = 1.1920928955078125e-05  // float
	groundGravityAgainst = -1.1920928955078125e-05 // float
)

// groundGravityOn reports whether this tick's values give the grounded gravity branch anything to do.
func (m *Mover) groundGravityOn() bool {
	return m.values.GroundGravityAccel > groundGravityMin || m.values.GroundGravityDecel > groundGravityMin
}

// groundGravity adds the grounded gravity of this tick to the velocity (see the file comment). normal is the ground's
// normal (up when there is none); right, forward and axes are the tick's throttles and yaw axes.
func (m *Mover) groundGravity(dt, right, forward float64, axes [2]float64, normal [3]float64) {
	if normal == ([3]float64{}) {
		normal = [3]float64{0, 1, 0}
	}
	v := [3]float64{0, f32(f32(-m.r.gravity*m.values.GravityScale) * f32(dt)), 0}
	along := f32(f32(f32(v[0]*normal[0])+f32(v[1]*normal[1])) + f32(v[2]*normal[2]))
	for i := range v {
		v[i] = f32(v[i] - f32(along*normal[i]))
	}
	sq := f32(f32(f32(v[0]*v[0])+f32(v[1]*v[1])) + f32(v[2]*v[2]))
	length := 0.0
	if sq > epsilonSq {
		length = refinedLength(sq)
	}
	v[1] = 0 // the mover's up is +y: its part goes
	sq = f32(f32(v[0]*v[0]) + f32(v[2]*v[2]))
	if sq >= epsilonSq {
		k := inverseLength(sq)
		v[0], v[2] = f32(f32(v[0]*k)*length), f32(f32(v[2]*k)*length)
	}
	wx, wz, _ := m.wish(right, forward, axes)
	scale := m.values.GroundGravityDecel
	if f32(f32(wx*v[0])+f32(wz*v[2])) >= groundGravityAgainst {
		scale = m.values.GroundGravityAccel
	}
	scale = f32(scale)
	m.Velocity = [3]float64{f32(m.Velocity[0] + f32(v[0]*scale)), m.Velocity[1], f32(m.Velocity[2] + f32(v[2]*scale))}
}
