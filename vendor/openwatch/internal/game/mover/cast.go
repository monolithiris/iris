// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import "openwatch/internal/game/contacts"

// The destination of a MoveTo whose node sets m_robustDstResolve. CODE,
// the state's enter: once the body is found to have a mover (the component test; none: the enter does nothing
// more), it moves the point by the capsule's offset from the normal and casts the capsule from the point
// toward the moved point; the cast runs only when m_robustDstResolve is set, and
// gives the point as it is otherwise. The cast makes a character body of the capsule at the point and moves
// it mover.cast.slices (3) times toward the target with its capsule scaled by mover.cast.step (1/3), 2/3 and 1 (radius and both
// sphere heights), mover.cast.rounds (5) rounds of the contact solver each, so a destination inside a wall or under an overhang
// comes out where the whole capsule fits. The flight's configure casts again when the destination moves.
//
// HYPOTHESIS (gap-ability-movement): the size scale is 1. multiplies the stance's height and radius by the float at
// mover +0xD5C, which the capsule resize sets from mover +0x4D4 held to 0.1..20, the mods' scalar of index
// 12; this mover runs no mod of index 12, which three movement states set in
// the install (graphs 0x1C7 pos 159 and 0x1537 pos 217 from entity variable 31210, default 1; graph 0x623 pos 18 from an entity's
// value). Refuted by a recorded flight of a body under such a mod whose destination is off by the scale.

// StanceHeight is the capsule's radius and full height of the body's stance (the mover block's StandRadius and StandHeight, or the
// crouch pair while it is crouched: tests the state's flag 2 at +0xD40), float32 as the client reads them from the loaded
// block (+0x434 and +0x430, +0x440 and +0x43C).
func (m *Mover) StanceHeight() (radius, height float64) {
	d := m.base
	if m.Crouched() {
		return f32(d.CrouchRadius), f32(d.CrouchHeight)
	}
	return f32(d.StandRadius), f32(d.StandHeight)
}

// CapsuleOffset is how far moves a MoveTo's point off the surface whose normal it names: horizontally the normal's flat
// part times its own length times the radius, vertically -(0.5 - 0.5 normal.y) times the full height, so
// the capsule hangs by its middle from a wall, by its head from a ceiling and stands on a floor.
func (m *Mover) CapsuleOffset(normal [3]float64) [3]float64 {
	radius, height := m.StanceHeight()
	n := vector32(normal)
	flat := 0.0
	if sq := f32(f32(n[0]*n[0]) + f32(n[2]*n[2])); sq > epsilonSq {
		flat = refinedLength(sq)
	}
	k := f32(flat * radius)
	return [3]float64{f32(k * n[0]), -f32(f32(0.5-f32(n[1]*0.5)) * height), f32(k * n[2])}
}

// CastCapsule is the client's destination cast (mover.cast.*): the body's capsule, standing on from, moved toward to in three
// slides of a growing capsule, and where it ends. False when the body has no map to cast in.
func (m *Mover) CastCapsule(from, to [3]float64) ([3]float64, bool) {
	if m.world == nil || m.world.Engine() == nil {
		return to, false
	}
	radius, height := m.StanceHeight()
	r := float32(radius)
	b := float32(height) - r
	body := contacts.NewCharacterBody(r, b, m.world.Engine(), m.category)
	target := contacts.V3{float32(to[0]), float32(to[1]), float32(to[2])}
	body.Teleport(contacts.V3{float32(from[0]), float32(from[1]), float32(from[2])})
	for i := 1; i <= m.r.castSlices; i++ {
		scale := float32(i) * m.r.castStep
		body.SetCapsule(scale*r, scale*b)
		at := body.Position()
		body.Move(contacts.V3{target[0] - at[0], target[1] - at[1], target[2] - at[2]}, 1.0/60, m.r.castRounds, false)
	}
	at := body.Position()
	return [3]float64{float64(at[0]), float64(at[1]), float64(at[2])}, true
}
