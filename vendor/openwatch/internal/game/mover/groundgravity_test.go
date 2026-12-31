// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"
)

// ballForm is the default body with Wrecking Ball's ball-form ground gravity (graph 0x1203's mover component:
// m_groundGravityAccelScalar = 1.75, m_groundGravityDecelScalar = 0).
func ballForm() *Mover {
	m := testMover()
	m.values.GroundGravityAccel = 1.75
	m.values.GroundGravityDecel = 0
	return m
}

// stockGroundGravity is 's grounded branch in float64: gravity times dt off the normal, flattened and scaled
// back to its length in the plane, times the scale.
func stockGroundGravity(g, dt, scale float64, n [3]float64) [3]float64 {
	v := [3]float64{0, -g * dt, 0}
	d := v[1] * n[1]
	v = [3]float64{-d * n[0], v[1] - d*n[1], -d * n[2]}
	length := math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])
	flat := math.Hypot(v[0], v[2])
	if flat == 0 {
		return [3]float64{}
	}
	return [3]float64{v[0] / flat * length * scale, 0, v[2] / flat * length * scale}
}

// On a 20 degree slope the ball gains the stock downhill speed each tick; a body without ground gravity (every common
// body: both fields 0) runs no grounded branch.
func TestGroundGravityRollsTheBallDownhill(t *testing.T) {
	t.Parallel()
	a := 20 * math.Pi / 180
	n := [3]float64{math.Sin(a), math.Cos(a), 0} // downhill is +x
	m := ballForm()
	if !m.groundGravityOn() || testMover().groundGravityOn() {
		t.Fatalf("ground gravity on: ball %v, default body %v", m.groundGravityOn(), testMover().groundGravityOn())
	}
	dt := 0.016
	m.groundGravity(dt, 0, 0, [2]float64{0, 1}, n)
	want := stockGroundGravity(m.r.gravity*m.values.GravityScale, dt, 1.75, n)
	if want[0] <= 0 || math.Abs(m.Velocity[0]-want[0]) > 1e-4 || m.Velocity[1] != 0 || math.Abs(m.Velocity[2]) > 1e-6 {
		t.Fatalf("velocity %v, stock %v", m.Velocity, want)
	}
}

// A wish against the downhill takes the decel (0 for the ball); flat ground gives nothing.
func TestGroundGravityAgainstTheWishTakesTheDecel(t *testing.T) {
	t.Parallel()
	a := 20 * math.Pi / 180
	m := ballForm()
	m.groundGravity(0.016, 1, 0, [2]float64{0, 1}, [3]float64{math.Sin(a), math.Cos(a), 0}) // strafe right along facing +z = -x
	if m.Velocity != ([3]float64{}) {
		t.Fatalf("against the wish with decel 0 the velocity became %v", m.Velocity)
	}
	m = ballForm()
	m.groundGravity(0.016, 0, 0, [2]float64{0, 1}, [3]float64{0, 1, 0})
	if math.Abs(m.Velocity[0])+math.Abs(m.Velocity[2]) > 1e-9 {
		t.Fatalf("flat ground moved the ball: %v", m.Velocity)
	}
}
