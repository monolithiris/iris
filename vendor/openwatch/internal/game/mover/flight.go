// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/stu/stuname"
)

const flightName = "flight"

// FlightStateClass is the free-flight state (the roles' modifier.flight): the body flies along its aim while it is on.
const FlightStateClass = stuname.STUStatescriptStateFlight

// FlightRateField is the state's field the client's class configures the modifier with (slot +0x1c0 =: modifier
// +0x18), 1.0 when the node has none: the jump/crouch tilt of the aim and the scale of the sideways input.
const FlightRateField = stuname.M_strafeScale

// flight is the client's free-flight modifier, hung while a STUStatescriptStateFlight state is on (the
// movement states' shared enter, the mover's factory). It takes two phases of every tick it covers:
// - the ground phase: out of any parent frame and off the ground (unless in
// the air already); no probe, no landing, jump or crouch (flightGround);
// - the velocity phase instead of friction, acceleration, the horizontal cap and gravity (flightVelocity).
//
// The spring, the velocity mods and the move run as on any tick.
type flight struct {
	rate float64 // m_strafeScale
}

func (*flight) Name() string  { return flightName }
func (*flight) carries() bool { return true }

// StartFlight hangs the free-flight modifier with the state's rate (FlightRateField); it lasts until the caller ends it.
func (m *Mover) StartFlight(rate float64) {
	m.give(&flight{rate: rate})
}

// EndFlight takes the modifier away at the state's exit. The client's modifier writes nothing when it goes: the next tick's
// own phases take the velocity it left.
func (m *Mover) EndFlight() {
	if m.Flying() {
		m.take(flightName)
	}
}

// Flying reports whether the flight is on.
func (m *Mover) Flying() bool { return m.Ability(flightName) != nil }

func (m *Mover) flightLive() *flight {
	f, _ := m.Ability(flightName).(*flight)
	return f
}

// flightGround is the modifier's ground phase: the body leaves its parent frame and the ground.
func (m *Mover) flightGround() {
	m.carryShift = [3]float64{} // it replaces the ground phase that carries: no carry while it flies
	if m.parent != 0 {
		m.Velocity = add32(m.Velocity, m.carrierVelocity)
		m.parent, m.parentSub = 0, 0
	}
	m.liftOff()
}

// flightVelocity is the modifier's velocity phase, float32 as the client:
// 1. the frame turned to the aim: the aim is the state's yaw and pitch; jump and crouch (through the mods of
// their intents) tilt its height by the rate along the way the forward input goes, or with no forward input make it
// straight up or down with the forward input 1; the frame's up is unit(aim x left), its forward unit(left x up), its
// right the tick's; the sideways input is multiplied by the rate;
// 2. the air phase on that frame: air friction and the terminal speeds' drag along its up;
// 3. the desired direction and speed on that frame and an acceleration toward direction x max(|v|, speed) in
// three dimensions at accel_air x run_forward x dt, with the walk's "do not pass the target" rule;
// 4. caps the speed off the frame's up to min(|v|, max(top, |v|)) = |v|: it never writes;
// 5. lift off.
//
// No gravity: the flight carries the body.
func (m *Mover) flightVelocity(s *tickState, rate float64) {
	fx, fz := f32(s.axes[0]), f32(s.axes[1])
	p := -f32(float64(int16(m.Pitch)) * turn) // the state's pitch is positive looking down
	sp, cp := f32(math.Sin(p)), f32(math.Cos(p))
	aim := [3]float64{f32(fx * cp), sp, f32(fz * cp)}
	u := aim
	right, forward := f32(rate*s.right), s.forward
	if s.jump != s.flyDown {
		tilt := rate
		if s.flyDown {
			tilt = -rate
		}
		switch {
		case forward > 0:
			u[1] = f32(u[1] + tilt)
		case forward < 0:
			u[1] = f32(u[1] - tilt)
		default:
			u = [3]float64{0, 1, 0}
			if s.flyDown {
				u[1] = -1
			}
			forward = 1
		}
	}
	if sq := squares(u[0], u[1], u[2]); sq >= epsilonSq {
		k := inverseLength(sq)
		if f32(k*sq) >= 0 {
			u = [3]float64{f32(u[0] * k), f32(u[1] * k), f32(u[2] * k)}
		} else {
			u = aim
		}
	} else {
		u = aim
	}
	left := [3]float64{fz, 0, -fx} // the tick's right (-fz, 0, fx), negated
	up := unit32(cross32(u, left))
	ahead, side := frameAxes(left, up)
	v := vector32(m.Velocity)
	along := dot32(v, up)
	horizontal := [3]float64{f32(v[0] - f32(up[0]*along)), f32(v[1] - f32(up[1]*along)), f32(v[2] - f32(up[2]*along))}
	m.frictionIn(s.dt, horizontal, along, false, &up)
	if squares(ahead[0], ahead[1], ahead[2]) >= epsilonSq {
		m.flightAccelerate(s.dt, right, forward, ahead, side)
	}
	m.liftOff()
}

// flightAccelerate is step 3 of flightVelocity: the desired direction and speed on the frame (its top speed
// against the frame's forward) and the three-dimensional acceleration toward it.
func (m *Mover) flightAccelerate(dt, right, forward float64, ahead, side [3]float64) {
	d := m.values
	lat, top, back := d.RunStrafe, d.RunForward, d.RunBackward
	if m.Crouched() {
		lat, top, back = d.CrouchStrafe, d.CrouchForward, d.CrouchBackward
	}
	fw := back
	if forward > 0 {
		fw = top
	}
	sl, sf := f32(lat*right), f32(forward*fw)
	var w [3]float64
	for i := range w {
		w[i] = f32(f32(sl*side[i]) + f32(sf*ahead[i]))
	}
	speed := -1.0
	if sq := squares(w[0], w[1], w[2]); sq >= epsilonSq {
		k := inverseLength(sq)
		w = [3]float64{f32(w[0] * k), f32(w[1] * k), f32(w[2] * k)}
		speed = f32(k * sq)
		if speed > 0 {
			var cap float64
			if dot := dot32(ahead, w); dot > 0 {
				cap = f32(f32(dot*f32(top-lat)) + lat)
			} else {
				cap = f32(f32(-dot*f32(back-lat)) + lat)
			}
			speed = math.Min(speed, cap)
		}
	}
	v := vector32(m.Velocity)
	current := -1.0
	if sv := dot32(v, v); sv >= epsilonSq {
		current = exactLength(sv)
	}
	if speed > 0 {
		speed = math.Max(current, speed)
	}
	delta := [3]float64{f32(f32(w[0]*speed) - v[0]), f32(f32(w[1]*speed) - v[1]), f32(f32(w[2]*speed) - v[2])}
	sd := dot32(delta, delta)
	if sd <= epsilonSq {
		return
	}
	length := exactLength(sd)
	if !(length > 0 && speed > 0) {
		return
	}
	most := f32(f32(d.AccelAir*d.RunForward) * f32(dt))
	k := math.Max(math.Min(f32(most/length), 1), 0)
	next := [3]float64{f32(f32(delta[0]*k) + v[0]), f32(f32(delta[1]*k) + v[1]), f32(f32(delta[2]*k) + v[2])}
	if current > tinyF && dot32(w, v) > 0 {
		limit := f32(math.Min(most, f32(speed-current)) + current)
		n := inverseLength(dot32(next, next))
		next = [3]float64{f32(f32(next[0]*n) * limit), f32(f32(next[1]*n) * limit), f32(f32(next[2]*n) * limit)}
	}
	m.Velocity = next
}

// dot32 is a dot product in float32, in the client's order (y + x) + z.
func dot32(a, b [3]float64) float64 {
	return f32(f32(f32(a[1]*b[1])+f32(a[0]*b[0])) + f32(a[2]*b[2]))
}

// unit32 is v times the normalisation factor of its squared length, with no test.
func unit32(v [3]float64) [3]float64 {
	k := inverseLength(dot32(v, v))
	return [3]float64{f32(v[0] * k), f32(v[1] * k), f32(v[2] * k)}
}

// frameAxes is (left, up): forward unit(left x up) and right -unit(left); with either too short or the two parallel
// nothing changes, so the tick's own axes stand (forward (fx, 0, fz), right -left).
func frameAxes(left, up [3]float64) ([3]float64, [3]float64) {
	keep := [3]float64{-left[2], 0, left[0]}
	side := [3]float64{-left[0], -left[1], -left[2]}
	if dot32(left, left) < epsilonSq || dot32(up, up) < epsilonSq {
		return keep, side
	}
	a, b := unit32(left), unit32(up)
	if math.Abs(math.Abs(dot32(b, a))-1) <= 1.1920929e-06 {
		return keep, side
	}
	return unit32(cross32(a, b)), [3]float64{-a[0], -a[1], -a[2]}
}
