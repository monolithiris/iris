// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

// A knockback is the server's push on a body, and the body's own client does not work it out. The client's mover has the
// operation (Mover::knockback, 0xC32420) and nothing that makes the velocity: a ModifyHealth state's rings and push are the
// server's (the client gives the state the base class, so it does nothing with them). The receiver's one caller is 0xB3DA60
// (at 0xB3DDE9; the other references to it are its unwind records). That caller reads no network stream: per frame it takes the
// local entity (id & 0xFFF table), its component 31 (STUCharacterMoverComponent, 0xBC0440 = bit 31) and moves out the mover's
// push array at +0x15B0 (pointer, +0x15B8 count, +0x15BC capacity | 0x80000000, 4 inline 16-byte entries at +0x15C0; ctor
// 0x5AFC72, dtor 0x5AFF90, move-out 0xB3A2C0), then passes each entry with r9b = 1, frame offset 0 and 5th argument 0
// (0xB3DDD3..0xB3DDE4). No code writes that array by displacement besides the ctor, dtor and move-out (scan of +0x15B0/+0x15B8,
// and +0x1590/+0x1598 through the second base, ds5): HYPOTHESIS, no stock message fills it, so a push reaches the owner only
// through the body's ch3 movement record (correction.go; retail sent one every frame, and a recorded Pharah self-knock shows the
// client's ring A holding the server's pushed velocity the tick after the push). In that branch (0xC326E9 -> 0xC32742) the
// receiver does two things, both CODE:
//
//  1. it adds the velocity times the body's knockback scale to the velocity for the one tick it lands on, the frame after the
//     mover's (0xC326E2), as a velocity entry of target 1 and op add (0xC32786 -> 0xC329C0, which keeps the difference the
//     add makes, 0xC32CCA..0xC32D57): a velocity entry of kind all lanes and operation add does (pushes.go). The scale is
//     the mods' index 0x1A applied to 1, held to 0 or more by the mods' pass (0xC3D3B2) and kept at +0x4DC (0xC3D63E), which
//     the receiver reads (0xC3268A) before the tick's pass runs: the scale of the tick before. A scale of 0 or less returns
//     with nothing hung (0xC326D5..0xC326D8 -> 0xC3282F);
//  2. it hangs a movement mod of the ground deceleration (index 4), op multiply, value mover.knockback_decel (0.01), through
//     0xC33F20 into the mods' list +0x6E0 (0xC327C2..0xC32809), from the push's frame to trunc(mover.knockback_time x the
//     command frames per second +- 0.5) = 20 ticks after it (0xC3278B..0xC3281E, the end set by 0xC356C0). Its priority is 0
//     (the 7th argument, 0xC327E5), so it folds with the statescript's mods by priority, then start (0xC2FAA0).
//
// That branch writes no knockback frame (+0xD54, the state's +20) and gives no other exception. The frame is written only by
// the other branch (r9b = 0 and the 5th argument set: a velocity entry of target 2, then [rsi+0D54h] = ebx at 0xC32737), which
// no caller takes; the mods' pass runs its windows (the ground acceleration the air one, the ground deceleration cut, the plain
// air deceleration up to mover.knockback_air_micros in the air: 0xC3D43B..0xC3D474) and its expiry 0xC3C920 (0xC3CBB2..0xC3CBC8)
// only while +0xD54 is not 0xFFFFFFFF. So a knocked body's state has no knockback frame and TrackMovement's bit 10 stays clear.

// knockEntry is a push that waits for the body's next tick: a velocity, or a function that answers with one.
type knockEntry struct {
	velocity [3]float64
	from     func(feet [3]float64) ([3]float64, bool)
}

// Knock pushes the body by a velocity in m/s at its next tick, whatever frame number that has. A pilot who is parked gets it when
// she is stepped again.
func (m *Mover) Knock(velocity [3]float64) {
	m.knocks = append(m.knocks, knockEntry{velocity: velocity})
}

// KnockFrom is Knock with the velocity asked for at the tick, from where the feet are then; false gives no push. A script that
// moves a body and pushes it in one frame needs it (the leaving of a mech: the teleport, then the throw).
func (m *Mover) KnockFrom(from func(feet [3]float64) ([3]float64, bool)) {
	m.knocks = append(m.knocks, knockEntry{from: from})
}

// KnockPending reports whether a push waits for the next tick.
func (m *Mover) KnockPending() bool { return len(m.knocks) != 0 }

// KnockedUntil is the command frame at which the newest push's ground-deceleration mod ends (frame + mover.knockback_time
// in ticks, beginKnock), 0 before any push. The owner's client computes no push itself (the receiver 0xC32420 takes its
// velocity only from the mover's push array, which its one caller 0xB3DA60 drains and nothing stock is seen to fill: the head),
// so the push and its mod are a server-only movement of the body for that window (match correctionPlayer.ServerMoves).
func (m *Mover) KnockedUntil() int { return m.knockedUntil }

// knockScaleMod is the index of the mods that scale a push (0x1A, the mods' pass 0xC3D0D7).
const knockScaleMod = 0x1A

// knockModInstance is the instance of a knockback's mod key: no statescript instance has it. HYPOTHESIS (gap-ability-movement):
// a knockback's mod sorts before a statescript mod of the same priority and start, since the client's list breaks that tie by
// the entries' 64-bit ids (0xC2FAA0), the receiver's from the mover's counter +0x1450 (0xC327C2); refuted by a recording of a
// push on a body under a statescript mod of index 4 with priority 0 that set or added in the same frame.
const knockModInstance = -1

// beginKnock runs at the start of the tick of command frame frame, before the tick's mods are taken: each waiting push becomes a
// velocity entry of this tick and hangs its mod of the ground deceleration for the knockback's ticks from it (knock.go's head).
// It uses the knockback scale of the tick before.
func (m *Mover) beginKnock(frame int) {
	for i, waiting := range m.knocks {
		velocity, gives := waiting.velocity, true
		if waiting.from != nil {
			velocity, gives = waiting.from(m.Position)
		}
		if !gives || !(m.knockScale > 0) {
			continue
		}
		velocity = scale32(velocity, m.knockScale)
		m.pushes = append(m.pushes, VelocityEntry{
			Kind: KindAll, Op: OpAdd, Vec: velocity, Start: frame, End: frame + 1, ID: [4]int{-1, -1, frame, i},
		})
		m.knockCount++
		m.knockedUntil = max(m.knockedUntil, frame+m.r.knockTicks)
		key := ModKey{knockModInstance, frame, m.knockCount}
		m.mods[key] = &Mod{
			Index: modDecelGround, Op: OpMultiply, Value: f32(m.r.knockFriction),
			Start: frame, End: frame + m.r.knockTicks, HasEnd: true, Key: key,
		}
	}
	m.knocks = nil
}
