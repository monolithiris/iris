// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package world

import "unsafe"

// PackedMovement is a Movement that has none of the optional blocks and no parent, with no pointer in it: the reels hold every body's
// records of their window, and the collector reads nothing of a block of these (reel.block).
type PackedMovement struct {
	frames [3]int // InputFrame, Frame and CrouchFrame, of which has says the ones there are
	has    [3]bool
	rest   [movementRest]byte
}

// movementRest is the size of a Movement from its first field with no pointer on: the pointers come first (Movement), which
// TestAPackedMovementGivesEveryFieldBack checks.
const movementRest = unsafe.Sizeof(Movement{}) - unsafe.Offsetof(Movement{}.Position)

func (m *Movement) rest() *[movementRest]byte {
	return (*[movementRest]byte)(unsafe.Pointer(&m.Position))
}

// Pack is m packed; false for one with a block or a parent, which cannot be.
func (m *Movement) Pack() (p PackedMovement, ok bool) {
	if m.Climb != nil || m.Ledge != nil || m.Pull != nil || m.Rolling != nil || m.Rope != nil || m.Parent != nil {
		return p, false
	}
	for i, frame := range [...]*int{m.InputFrame, m.Frame, m.CrouchFrame} {
		if frame != nil {
			p.frames[i], p.has[i] = *frame, true
		}
	}
	p.rest = *m.rest()
	return p, true
}

// UnpackedMovement is a Movement with its frames beside it, so that one packed comes back as one object.
type UnpackedMovement struct {
	Movement
	frames [3]int
}

// Unpack makes the Movement p was packed from in room, which holds nothing yet.
func (p *PackedMovement) Unpack(room *UnpackedMovement) *Movement {
	room.frames = p.frames
	for i, frame := range [...]**int{&room.InputFrame, &room.Frame, &room.CrouchFrame} {
		if p.has[i] {
			*frame = &room.frames[i]
		}
	}
	*room.rest() = p.rest
	return &room.Movement
}

// Same reports whether m and o are the same state: the same values and frames, and the very same blocks and parent.
func (m *Movement) Same(o *Movement) bool {
	if m == nil || o == nil || m == o {
		return m == o
	}
	if !sameFrame(m.InputFrame, o.InputFrame) || !sameFrame(m.Frame, o.Frame) || !sameFrame(m.CrouchFrame, o.CrouchFrame) {
		return false
	}
	a := *m
	a.InputFrame, a.Frame, a.CrouchFrame = o.InputFrame, o.Frame, o.CrouchFrame
	return a == *o
}

func sameFrame(a, b *int) bool { return a == b || a != nil && b != nil && *a == *b }
