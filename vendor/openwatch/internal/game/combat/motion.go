// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import "openwatch/internal/vec"

// restAlong is how far along its step a projectile comes to rest when what it meets is t along it: 5 mm short of the
// contact, back along its flight, or where the step began when the contact is under 5 mm from it, after LeSqueed's
// vm-casc-parser commit b8be366c. CODE (the projectile's hit 0xD75500, vm's reading): the rest point it keeps at the hit
// record's +0x70, which its place +0xE0 takes and the knock reads as the explosion's point (0xD705A3), is the ray's contact
// less 0.005 times the unit vector from the step's start to it (0xD7601D..0xD76033, the 0.005 at 0x265A120) when the
// contact is at least 2.5e-5 squared metres from the start (0xD75CA4), else the start. MEASURED (vm, the session of
// 2026-10-18): a rocket fired straight down on a floor at 2.0 rests at 2.004999.
func restAlong(t float64) float64 {
	if t*t < restMinSquared {
		return 0
	}
	return t - restBack
}

// place32 is a projectile's place as its client keeps it: a float32 vector (the place +0xE0 the fly 0xD6FC80 moves and the
// knock reads, SSE single floats), after LeSqueed's vm-casc-parser commit b8be366c. CODE; what it changes is measured there:
// a rocket fired straight down (SpawnAim) drifts its yaw's 4e-8 of the vertical sideways, under the float32 step at the
// body's place, so its rest keeps the feet's x and z bit for bit and its push has no sideways part.
func place32(v Vec) Vec {
	return Vec{float64(float32(v[0])), float64(float32(v[1])), float64(float32(v[2]))}
}

// The rest point's back-off from the contact and the squared length under which it stays at the step's start (restAlong).
const (
	restBack       = 0.005
	restMinSquared = 2.5e-5
)

// G is the gravity on a projectile that has stuck so many times: the sum of the motions that act, those that are AfterStick only
// from the first stick on (Projectile_ApplyMotion, RVA 0xD71A70).
func (f Flight) G(sticks int) float64 {
	g := 0.0
	for _, motion := range f.Gravity {
		if !motion.AfterStick || sticks > 0 {
			g += motion.G
		}
	}
	return g
}

// move is what one tick does to a projectile with nothing in its way.
type move struct {
	from, to      Vec // the step's ends, once it is cut
	direction     Vec
	length        float64
	before, after Vec     // the velocity at its start and at its end, gravity taken in
	fraction      float64 // the share of the tick it flies: under 1 when its lifetime or its range runs out in it
	ends          bool    // it does run out in it
}

// plan is the rocket's next step, as the client makes it (Projectile_FlightStep, RVA 0xD6FC80, dt 0.016 s): gravity comes off the
// vertical velocity first and the new velocity makes the move. The end of the lifetime or the range cuts it
// (Projectile_ClampLifetimeRange, RVA 0xD72C80).
func (r *Rocket) plan() move {
	m := move{from: r.Position, before: r.Velocity, after: r.Velocity, fraction: 1}
	m.after[1] -= Tick * r.Flight.G(r.Sticks)
	if r.Left <= Tick+epsilon {
		m.fraction, m.ends = max(0, r.Left/Tick), true
	}
	step := Tick
	if r.SpeedScale > 0 { // the projectile's +0x1B0 times the step (0xD704A0); 0 is a rocket made before speedScale ran
		step *= r.SpeedScale
	}
	if r.Flight.Instant {
		step, m.ends = r.Flight.Range, true
	}
	full := Vec{m.after[0] * step, m.after[1] * step, m.after[2] * step}
	if reach := r.Flight.Range; reach > 0 {
		if length := vec.Length(full); length > epsilon && r.Path+length*m.fraction > reach {
			m.fraction, m.ends = max(0, (reach-r.Path)/length), true
		}
	}
	for i := range m.to {
		m.to[i] = m.from[i] + full[i]*m.fraction
	}
	// The wobble motions move the place sideways by their change over the tick (0xD71A70 -> 0xD72340, in the motion loop at
	// 0xD70410 before the clamp 0xD72C80), from the age at the tick's start, by the velocity after gravity, until the first
	// bounce. HYPOTHESIS: the swept step covers the shift (from stays, to takes it) and the path counts it.
	m.length = vec.Length(full) * m.fraction
	if r.bounces == 0 && len(r.Flight.Wobble) > 0 {
		for _, w := range r.Flight.Wobble {
			s := w.shift(r.Random, m.after, float32(r.Flown), float32(Tick))
			for i := range m.to {
				m.to[i] += float64(s[i])
			}
		}
		m.length = vec.Length(vec.Sub(m.to, m.from))
	}
	if m.length > epsilon {
		m.direction = vec.Normalize(vec.Sub(m.to, m.from))
	}
	return m
}

// settle makes the move: the whole of it when nothing was hit, its place kept in float32 (place32).
func (r *Rocket) settle(m move) {
	r.Position, r.Velocity = place32(m.to), m.after
	r.Path += m.length
	r.Left -= Tick * m.fraction
	r.Flown += Tick * m.fraction
}

// hitAt makes the move only as far as t along it. The velocity there is the client's: on the line from the old to the new one at the hit's share of the step (v =
// (v_new - v_old) * f + v_old). The projectile comes to rest 5 mm short of the contact (restAlong), its place in float32
// (place32): the point it explodes, sticks or lies at.
func (r *Rocket) hitAt(m move, t float64) Vec {
	along := 0.0
	if m.length > epsilon {
		along = t / m.length
	}
	point := place32(Along(m.from, m.direction, restAlong(t)))
	f := along * m.fraction
	r.Position = point
	for i := range r.Velocity {
		r.Velocity[i] = (m.after[i]-m.before[i])*f + m.before[i]
	}
	r.Path += t
	r.Left -= Tick * f
	r.Flown += Tick * f
	return point
}
