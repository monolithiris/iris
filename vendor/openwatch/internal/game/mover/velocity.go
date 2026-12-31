// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import "math"

// ---- 7. velocity

// friction slows the horizontal velocity the context had, and in the air the quadratic drag
// toward the terminal velocity while falling. The base part goes with the run speed of the tick,
// the part per speed with the body's own.
func (m *Mover) friction(dt float64, horizontal [3]float64, vertical float64, grounded bool) {
	m.frictionIn(dt, horizontal, vertical, grounded, nil)
}

// frictionIn is friction in a context whose up is up (nil: (0, 1, 0)): horizontal is the velocity square to it, vertical the
// speed along it, and the drag acts along it (a rope's context, rope.go; after commit c6a7e5c6
// mover/velocity.go). With the world's up it is friction exactly.
func (m *Mover) frictionIn(dt float64, horizontal [3]float64, vertical float64, grounded bool, up *[3]float64) {
	d := m.values
	var base, baseSpeed, perSpeed float64
	if grounded {
		base, baseSpeed, perSpeed = d.DecelGroundBase, d.DecelGroundBaseSpeed, d.DecelGroundPerSpeed
	} else {
		base, baseSpeed, perSpeed = d.DecelAirBase, d.DecelAirBaseSpeed, d.DecelAirPerSpeed
	}
	// float32 as the client's friction: the horizontal speed by the refined square root, the rate from the
	// base part and the part per speed, the slowing along the unit vector against the velocity (refined rsqrtps), added to
	// the velocity.
	// In the air with no gravity (scale +0x4A0 == 0 under the in-air flags 0x80000C) the client's friction (its first
	// branch) slows the whole velocity (+0xDD0), not the context's part off its up (+0x30): Echo's flight (st23) loses speed on
	// all of |v|, its 28 m/s up among it.
	if !grounded && d.GravityScale == 0 {
		horizontal = vector32(m.Velocity)
	}
	hx, hy, hz := f32(horizontal[0]), f32(horizontal[1]), f32(horizontal[2])
	speed := exactLength(squares(hx, hy, hz))
	rate := f32(f32(f32(max(0.0, f32(speed-baseSpeed))*perSpeed)*m.base.RunForward) + f32(base*d.RunForward))
	slow := math.Min(speed, f32(f32(dt)*rate))
	ux, uy, uz := -hx, -hy, -hz
	if sq := squares(ux, uy, uz); sq >= epsilonSq {
		k := inverseLength(sq)
		ux, uy, uz = f32(ux*k), f32(uy*k), f32(uz*k)
	}
	vy := m.Velocity[1]
	if uy != 0 {
		vy = f32(vy + f32(slow*uy))
	}
	m.Velocity = [3]float64{f32(m.Velocity[0] + f32(slow*ux)), vy, f32(m.Velocity[2] + f32(slow*uz))}
	if grounded {
		return
	}
	terminal := d.TerminalVelocity
	if vertical > 0 {
		terminal = d.TerminalVelocityUp
	}
	if terminal <= capTiny {
		return
	}
	m.Velocity = m.airDrag(dt, vertical, terminal, up)
}

// airDrag is the velocity after the air's drag: the rate
// |gravity * scale / terminal^2 * vertical| against the velocity's part along up, times dt, and no longer than the velocity.
func (m *Mover) airDrag(dt, vertical, terminal float64, up *[3]float64) [3]float64 {
	axis := [3]float64{0, 1, 0}
	if up != nil {
		axis = *up
	}
	rate := -math.Abs(f32(f32(f32(m.r.gravity*m.values.GravityScale)/f32(terminal*terminal)) * vertical))
	var change [3]float64
	for k := range change {
		change[k] = f32(f32(rate*f32(vertical*axis[k])) * f32(dt))
	}
	length := 0.0
	if sq := squares(change[0], change[1], change[2]); sq > epsilonSq {
		length = f32(sq * inverseLength(sq))
	}
	if speed := exactLength(squares(m.Velocity[0], m.Velocity[1], m.Velocity[2])); length > speed {
		k := f32(speed / length)
		change = [3]float64{f32(change[0] * k), f32(change[1] * k), f32(change[2] * k)}
	}
	return add32(m.Velocity, change)
}

// wish is the direction (x, z) and speed the throttles ask for: the strafe and the
// forward throttle each times its speed, along the right and forward axes; the vector's length by the refined rsqrtps;
// the speed the shorter of that and the direction's top speed. A wish of no length has the speed -1.
func (m *Mover) wish(right, forward float64, axes [2]float64) (float64, float64, float64) {
	d := m.values
	crouched := m.Crouched()
	strafe := d.RunStrafe
	if crouched {
		strafe = d.CrouchStrafe
	}
	var ahead float64
	switch {
	case forward > 0 && crouched:
		ahead = d.CrouchForward
	case forward > 0:
		ahead = d.RunForward
	case crouched:
		ahead = d.CrouchBackward
	default:
		ahead = d.RunBackward
	}
	fx, fz := f32(axes[0]), f32(axes[1])
	across := f32(strafe * right)
	along := f32(forward * ahead)
	wx := f32(f32(across*-fz) + f32(along*fx))
	wz := f32(f32(across*fx) + f32(along*fz))
	sq := f32(f32(wx*wx) + f32(wz*wz)) // (x*x + y*y) + z*z, y is 0
	if sq < epsilonSq {
		return wx, wz, -1
	}
	k := inverseLength(sq)
	length := f32(k * sq)
	wx, wz = f32(wx*k), f32(wz*k)
	if length > 0 {
		length = math.Min(length, m.capOf(wx, wz, 1.0, axes))
	}
	return wx, wz, length
}

// capOf is the top speed in a direction: strafe speed, blended toward the forward or backward one by the cosine to
// the facing.
func (m *Mover) capOf(dx, dz, length float64, axes [2]float64) float64 {
	d := m.values
	crouched := m.Crouched()
	strafe := d.RunStrafe
	if crouched {
		strafe = d.CrouchStrafe
	}
	if length < capTiny {
		return strafe
	}
	fx, fz := f32(axes[0]), f32(axes[1])
	dot := f32(f32(fx*dx) + f32(fz*dz))
	if dot > 0 {
		ahead := d.RunForward
		if crouched {
			ahead = d.CrouchForward
		}
		return f32(f32(f32(dot/length)*f32(ahead-strafe)) + strafe)
	}
	back := d.RunBackward
	if crouched {
		back = d.CrouchBackward
	}
	return f32(f32(f32(-dot/length)*f32(back-strafe)) + strafe)
}

// accelerate turns the horizontal velocity toward the wish: the velocity's length and unit
// vector by the refined rsqrtps (a speed of -1 for a velocity of no length), the target speed the wish or the speed if
// that is more, the step toward target times direction by the rate, and a step that keeps its speed grows to the speed
// plus the rate up to the target when it points along the wish.
func (m *Mover) accelerate(dt, right, forward float64, axes [2]float64, grounded bool) {
	m.accelerateUp(dt, right, forward, axes, grounded, [3]float64{0, 1, 0})
}

// capSpeed holds the horizontal speed to the direction's top speed, or to what it was before this tick if that
// was more.
func (m *Mover) capSpeed(horizontal [3]float64, axes [2]float64) {
	m.capSpeedFrom(exactLength(squares(f32(horizontal[0]), 0, f32(horizontal[2]))), axes)
}

// capSpeedFrom is capSpeed with the speed before the tick given: the context's horizontal speed (a rope's context takes it
// square to the rope while the cap holds the speed square to the world's up: rope.go).
func (m *Mover) capSpeedFrom(before float64, axes [2]float64) {
	vx, vy, vz := f32(m.Velocity[0]), m.Velocity[1], f32(m.Velocity[2])
	squared := squares(vx, 0, vz)
	speed := exactLength(squared)
	cap := m.capOf(vx, vz, speed, axes)
	allowed := math.Min(speed, math.Max(cap, before))
	if math.Abs(speed-allowed) > m.r.landLimit && squared >= epsilonSq {
		k := inverseLength(squared)
		m.Velocity = [3]float64{f32(f32(vx*k) * allowed), vy, f32(f32(vz*k) * allowed)}
	}
}

// Intents of the movement mods that shape the throttles: forward,
// backward and strafe.
const (
	forwardIntent  = 17
	backwardIntent = 18
	strafeIntent   = 19
)

// shapeThrottles is what the mods do to the throttles before they become a wish: forward and backward are
// each their own non-negative intent (the forward key, the back key), the strafe is the magnitude of the right throttle;
// each goes through the mods of its intent (the wall climb's: strafing set to 0, backward x0.4), then forward is
// forward - backward and the strafe gets its sign back, both held to -1..1. With no such mods they come out unchanged.
func shapeThrottles(active []*Mod, right, forward float64) (float64, float64) {
	if len(active) == 0 {
		return right, forward
	}
	ahead := intent(active, forwardIntent, max(forward, 0))
	back := intent(active, backwardIntent, -min(forward, 0))
	strafe := intent(active, strafeIntent, math.Abs(right))
	if right < 0 {
		strafe = -strafe
	}
	right = max(min(f32(strafe), 1), -1)
	forward = max(min(f32(ahead-back), 1), -1)
	return right, forward
}
