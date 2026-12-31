// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"slices"
)

// Thrust is a state of class STUStatescriptStateAccelerate that is on: the client's mover controller of type 6 (0xc433f0), which the
// state's begin fills (0xd31180, 0xd2bdc0) and its exit takes away, each a frame after the script saw it. It accelerates the body
// (slot 0xc42910) before the tick's own friction, acceleration and gravity:
//
// With a = |Vector|, U = Vector / a and S = Speed it adds dt * Vector to the velocity, and then, for a speed s along U above 0,
// takes dt * min(a, a * s / S^2) along U away again. So the gain gets smaller as the body gets faster and is none at s = S^2.
// Raising the vertical speed lifts the body off (0xbc0370), as a push does (pushes.go).
type Thrust struct {
	Vector [3]float64 // m_acceleration
	Speed  float64    // m_terminalVelocity, DefaultThrustSpeed without one
	Key    [3]int     // the instance, the state and the count of its activations
	// ServerRun: the state's instance is one no client runs (ServerPushedUntil).
	ServerRun bool

	start, end int // the frames it acts in, as a velocity entry's
}

// DefaultThrustSpeed is the Speed of a state that names none.
const DefaultThrustSpeed = 9999999

func (t *Thrust) acts(frame int) bool { return t.start <= frame && frame < t.end }

// TrackThrusts takes the thrust states that are on after the script's frame, with the frames of TrackStatePushes. A thrust keeps the
// vector and the speed it had when it was new.
func (m *Mover) TrackThrusts(active []Thrust, frame int) {
	on := make(map[[3]int]bool, len(active))
	for _, t := range active {
		on[t.Key] = true
		if held := m.thrusts[t.Key]; held != nil && held.end == openEnd {
			continue
		}
		if m.thrusts == nil {
			m.thrusts = map[[3]int]*Thrust{}
		}
		t.start, t.end = frame+1, openEnd
		m.thrusts[t.Key] = &t
	}
	for key, t := range m.thrusts {
		if on[key] {
			continue
		}
		if t.end == openEnd {
			t.end = frame + 1
		} else if t.end <= frame {
			delete(m.thrusts, key)
		}
	}
}

// thrustPhase accelerates the body by the thrusts that act in the frame.
func (m *Mover) thrustPhase(frame int, dt float64) {
	active := make([]*Thrust, 0, len(m.thrusts))
	for _, thrust := range m.thrusts {
		if !thrust.acts(frame) {
			continue
		}
		active = append(active, thrust)
	}
	if len(active) == 0 {
		return
	}
	m.keepNotGround = false
	slices.SortFunc(active, func(a, b *Thrust) int { return slices.Compare(a.Key[:], b.Key[:]) }) // the oldest first
	before := m.Velocity[1]
	for _, t := range active {
		m.Velocity = thrusted(m.Velocity, t, dt)
		if t.ServerRun {
			m.serverPushedUntil = max(m.serverPushedUntil, frame+1)
		}
	}
	m.liftOffAfterRise(before, m.r.thrustLift)
}

// thrusted is the velocity after a thrust's step of dt (0xc42910), every product and sum of it a float32.
func thrusted(v [3]float64, t *Thrust, dt float64) [3]float64 {
	w := t.Vector
	a := f32(math.Sqrt(dot3(w, w)))
	if a < capShortest {
		return v
	}
	var unit [3]float64
	for i := range v {
		v[i] = f32(v[i] + f32(dt*w[i]))
		unit[i] = f32(w[i] / a)
	}
	if along := dot3(v, unit); along > 0 {
		drag := math.Min(a, f32(f32(a/f32(t.Speed*t.Speed))*along))
		for i := range v {
			v[i] = f32(v[i] - f32(f32(drag*unit[i])*dt))
		}
	}
	return v
}
