// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import "math"

const launchName = "launch"

// launch is a body thrown into the air: for a window, or until it lands, the air acceleration is a fraction of normal,
// and holding jump adds upward speed for a limited time. A module starts it (StartLaunch).
type launch struct {
	control, thrust, thrustLeft, time float64
	airborne                          bool
}

func (*launch) Name() string { return launchName }

func (l *launch) airControl() float64 { return l.control }

// StartLaunch starts a launch: for window seconds, or until the body lands, the air acceleration is control times
// the normal, and while jump is held the body gains thrust m/s^2 upward, for thrustSeconds of holding.
func (m *Mover) StartLaunch(control, thrust, thrustSeconds, window float64) {
	m.give(&launch{control: control, thrust: thrust, thrustLeft: thrustSeconds, time: window})
}

// Launching reports whether a launch is on.
func (m *Mover) Launching() bool { return m.Ability(launchName) != nil }

// afterVelocity is one tick of the launch: the hold-jump thrust, and the end (the window, or the landing).
func (state *launch) afterVelocity(m *Mover, dt float64, grounded, jump bool) {
	if !grounded {
		state.airborne = true
	}
	state.time -= dt
	if state.time <= 0 || (grounded && state.airborne) {
		m.take(launchName)
		return
	}
	if jump && !grounded && state.thrustLeft > 0 {
		step := math.Min(dt, state.thrustLeft)
		m.Velocity[1] = f32(m.Velocity[1] + state.thrust*step)
		state.thrustLeft -= step
	}
}

// StopFlightAndLaunch ends both on the spot (no landing): a body that no longer has what it flew with.
func (m *Mover) StopFlightAndLaunch() {
	m.take(flightName)
	m.take(launchName)
}
