// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import "math"

const setPositionName = "set-position"

// SetPositionStateClass is the state that holds a body at a point (STUStatescriptStateSetMoverPosition): the mission units'
// arrival 0x0F68 n22.
const SetPositionStateClass = "STUStatescriptStateSetMoverPosition"

// setPosition is the client's mover modifier class 5, hung while a STUStatescriptStateSetMoverPosition state is on: the begin
// (shared with the mover-modifier family) hangs it and its end takes it off; its kind getter (slot 56,
// ) answers 5; the factory case 5 builds (0x40 bytes), whose phases are all the mover's own
// but the before-move step, and whose activation and
// deactivation are empty. SetPositionFields are what the configure writes.
type setPosition struct {
	SetPositionFields
}

// SetPositionFields are the modifier's fields as the state's configure
// writes them from the node: +0x20 the point m_position (+0xF8, a vector; m_constraint, +0xF0, then applies its rule,
// not read here, the data's one node names none) and the byte +0x30 m_updateVel (+0x100, a bool, false when absent).
type SetPositionFields struct {
	At        [3]float64
	UpdateVel bool
}

const (
	setPositionLeast = 1.1920929e-05 // the least step that updates the velocity
	setPositionFast  = 100.0         // the most speed it gives
)

func (*setPosition) Name() string { return setPositionName }

// StartSetPosition hangs class 5 with the node's fields; it lasts until EndSetPosition.
func (m *Mover) StartSetPosition(f SetPositionFields) {
	if sp := m.setPositionOn(); sp != nil {
		sp.SetPositionFields = f // the configure runs again while the state is on (slot 25 is the begin's)
		return
	}
	m.give(&setPosition{SetPositionFields: f})
}

// EndSetPosition takes class 5 off.
func (m *Mover) EndSetPosition() {
	if m.SetPosition() {
		m.take(setPositionName)
	}
}

// SetPosition reports whether class 5 is on.
func (m *Mover) SetPosition() bool { return m.Ability(setPositionName) != nil }

func (m *Mover) setPositionOn() *setPosition {
	if sp, ok := m.Ability(setPositionName).(*setPosition); ok {
		return sp
	}
	return nil
}

// setPositionStep is the before-move step of class 5: the body goes to the point (+0x20) this tick, and the move
// places it there instead of sweeping (the step returns 1). With +0x30 and a step over 1.1920929e-05 s the velocity
// becomes (point - place) / step, held to at most 100 m/s along its own direction.
func (m *Mover) setPositionStep(sp *setPosition, from [3]float64, step float64) [3]float64 {
	at := [3]float64{f32(sp.At[0]), f32(sp.At[1]), f32(sp.At[2])}
	if sp.UpdateVel && step > setPositionLeast {
		v := [3]float64{f32((at[0] - from[0]) / step), f32((at[1] - from[1]) / step), f32((at[2] - from[2]) / step)}
		if length := f32(math.Sqrt(v[0]*v[0] + v[1]*v[1] + v[2]*v[2])); length > setPositionFast {
			k := f32(setPositionFast / length)
			v = [3]float64{f32(k * v[0]), f32(k * v[1]), f32(k * v[2])}
		}
		m.Velocity = v
	}
	return at
}
