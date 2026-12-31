// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"
)

// flightMover is a test mover in the flight with the given run speeds and air acceleration; no air friction or terminal drag
// unless the test sets them.
func flightMover(rate float64) *Mover {
	m := testMover()
	m.values = m.data
	m.values.RunForward, m.values.RunBackward, m.values.RunStrafe, m.values.AccelAir = 12, 8, 8, 35
	m.values.DecelAirBase, m.values.DecelAirBaseSpeed, m.values.DecelAirPerSpeed = 0, 0, 0
	m.values.TerminalVelocity, m.values.TerminalVelocityUp = 0, 0
	m.flags |= fellFlag
	m.StartFlight(rate)
	return m
}

// flyFor runs the flight's velocity phase n ticks and adds the moves up (no world: the position is the sum of v dt).
func flyFor(m *Mover, s tickState, n int) [3]float64 {
	var p [3]float64
	for range n {
		m.flightVelocity(&s, m.flightLive().rate)
		for i := range p {
			p[i] += m.Velocity[i] * s.dt
		}
	}
	return p
}

// pitchUnits40Up is the state's pitch of an aim 40 degrees up (positive looks down).
var pitchUnits40Up = -7282

// A forward input flies the body along its aim, up included, at the forward speed with no gravity (: the frame
// turned to the aim, the acceleration in three dimensions at accel_air x run_forward a second).
func TestAFreeFlightGoesAlongTheAimAtTheForwardSpeed(t *testing.T) {
	t.Parallel()
	m := flightMover(0)
	m.Pitch = pitchUnits40Up
	s := tickState{dt: 0.016, forward: 1, axes: [2]float64{0, 1}}
	flyFor(m, s, 60)
	want := [3]float64{0, 12 * math.Sin(40*math.Pi/180), 12 * math.Cos(40*math.Pi/180)}
	for i := range want {
		if math.Abs(m.Velocity[i]-want[i]) > 0.01 {
			t.Fatalf("velocity %v, want %v (along the 40 degree aim at 12 m/s)", m.Velocity, want)
		}
	}
}

// With no input the desired speed is -1: nothing accelerates, the velocity is held (here with no air friction).
func TestAFreeFlightWithNoInputHoldsTheVelocity(t *testing.T) {
	t.Parallel()
	m := flightMover(1)
	m.Velocity = [3]float64{3, 2, 1}
	flyFor(m, tickState{dt: 0.016, axes: [2]float64{0, 1}}, 30)
	if !near(m.Velocity, [3]float64{3, 2, 1}) {
		t.Fatalf("velocity %v, want (3, 2, 1) held", m.Velocity)
	}
}

// Jump with no forward input turns the aim straight up and the forward input to 1.
func TestAFreeFlightJumpWithNoForwardInputFliesStraightUp(t *testing.T) {
	t.Parallel()
	m := flightMover(1)
	flyFor(m, tickState{dt: 0.016, jump: true, axes: [2]float64{0, 1}}, 60)
	if math.Abs(m.Velocity[1]-12) > 0.01 || math.Abs(m.Velocity[0]) > 1e-4 || math.Abs(m.Velocity[2]) > 1e-4 {
		t.Fatalf("velocity %v, want (0, 12, 0)", m.Velocity)
	}
	m = flightMover(1)
	flyFor(m, tickState{dt: 0.016, jump: true, flyDown: true, axes: [2]float64{0, 1}}, 10) // both: no tilt, no input
	if !near(m.Velocity, [3]float64{}) {
		t.Fatalf("jump and crouch together: velocity %v, want none", m.Velocity)
	}
}

// The rate scales the sideways input: the Boosters' 0 (0x47E n58) fly straight, Echo's 1 (0x1BB6 n29) strafes. The old hand
// rule (velocity = aim x a ramped speed, input ignored) flew both straight: the difference after one second is logged.
func TestAFreeFlightsRateScalesTheSidewaysInput(t *testing.T) {
	t.Parallel()
	s := tickState{dt: 0.016, forward: 1, right: 1, axes: [2]float64{0, 1}}
	boost := flightMover(0)
	pb := flyFor(boost, s, 62)
	if math.Abs(boost.Velocity[0]) > 1e-5 || math.Abs(pb[0]) > 1e-5 {
		t.Fatalf("rate 0: velocity %v moved %v sideways, want none", boost.Velocity, pb)
	}
	echo := flightMover(1)
	pe := flyFor(echo, s, 62)
	if math.Abs(echo.Velocity[0]) < 1 {
		t.Fatalf("rate 1: velocity %v, want a sideways part", echo.Velocity)
	}
	// The old rule: straight along the aim at min(run, speed + accel x run x dt), from rest.
	var old [3]float64
	now := 0.0
	for range 62 {
		now = math.Min(12, now+f32(35*12)*0.016)
		old[2] += now * 0.016
	}
	t.Logf("1 s Echo flight, forward+right: stock (%.3f, %.3f, %.3f) m, old rule (0, 0, %.3f) m, difference %.0f mm",
		pe[0], pe[1], pe[2], old[2], 1000*math.Hypot(pe[0], pe[2]-old[2]))
	t.Logf("1 s Boosters, forward+right: stock (%.3f, %.3f, %.3f) m, old rule (0, 0, %.3f) m, difference %.0f mm",
		pb[0], pb[1], pb[2], old[2], 1000*math.Abs(pb[2]-old[2]))
}

// The flight ends with the state: the modifier goes and writes nothing.
func TestAFreeFlightsEndLeavesTheVelocity(t *testing.T) {
	t.Parallel()
	m := flightMover(1)
	m.Velocity = [3]float64{20, 1, 0}
	m.EndFlight()
	if m.Flying() || m.Velocity != [3]float64{20, 1, 0} {
		t.Fatalf("after the end: flying %v velocity %v, want off and (20, 1, 0)", m.Flying(), m.Velocity)
	}
}
