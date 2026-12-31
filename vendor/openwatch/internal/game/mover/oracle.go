// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import "openwatch/internal/game/contacts"

// ClientState is the part of the client's movement state (0x370 bytes, the prediction ring's) the step oracle (s61,
// match TestStepOracleProbe) puts into a mover before one step: the flags +0, the place +0x70 (in the parent's frame
// with a parent), the velocity +0x90 (the world's: WorldFrameFlag), the spring offsets +0x2C/+0x30, the spring speed
// +0x3C and the parent +0x360/+0x364.
type ClientState struct {
	Flags                        int
	Parent, Sub                  uint32
	Place, Velocity              [3]float64
	Spring, Spring2, SpringSpeed float64
}

// Impose puts a client state into the mover (test oracle only). With a parent the body stands where the parent's frame
// held the place a tick before (the carry of the step then moves it as the parent moved).
func (m *Mover) Impose(s ClientState) {
	m.flags = s.Flags
	m.Velocity = s.Velocity
	m.spring, m.spring2, m.springSpeed = s.Spring, s.Spring2, s.SpringSpeed
	m.springGrid()
	m.parent, m.parentSub = s.Parent, s.Sub
	if s.Parent == 0 || m.carrier == nil {
		m.Position = s.Place
	} else {
		m.local = s.Place
		if at, rotation, ok := m.carrier(s.Parent, s.Sub, true); ok {
			m.Position = fromFrame(at, rotation, s.Place)
			m.placed = m.Position
		}
	}
	if m.body != nil {
		m.body.Teleport(contacts.V3{float32(m.Position[0]), float32(f32(m.Position[1] + m.lift())), float32(m.Position[2])})
	}
}

// Springs are the spring offsets and the spring speed (state +0x2C, +0x30, +0x3C), for the step oracle.
func (m *Mover) Springs() (float64, float64, float64) { return m.spring, m.spring2, m.springSpeed }

// ImposeBodyAt puts the body (not its place in the parent's frame) at a world place (test oracle only, s64): the client's body
// stands where its last move left it, which the carry of the next step measures from.
func (m *Mover) ImposeBodyAt(w [3]float64) {
	m.Position = w
	if m.body != nil {
		m.body.Teleport(contacts.V3{float32(w[0]), float32(f32(w[1] + m.lift())), float32(w[2])})
	}
}

// ImposeBudget sets the engine body's adaptive round budget (client mover +0x14E4), for the step oracle.
func (m *Mover) ImposeBudget(n int) { m.engineBody().Budget = n }
