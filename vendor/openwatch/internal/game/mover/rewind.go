// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/vec"
)

// A rewind of the body (a recall) and a dash (a blink), which the statescript asks for and the match hands to the
// mover: the mover walks each on its next tick, as the client's own mover walks them on its own.
//
// The place a rewind goes back to is its history keeper's (script/nodes historyKeeper, STUStatescriptStateHistoryBuilder): the keeper's ring entry
// the rewinder's begin picks by its seconds back. The client's rewinder tick eases only the
// drawn body along the ring: it runs at the render rate (a live probe, 2026-11-14: ticks 2-3 ms apart, now - begin over the
// 0.9 s length), and the client's mover holds the body still where the rewind began, or where a correction during the hold
// put it, for the whole length (its records equal the server's previous frame at each of the 55 frames a server that eased
// the body along the ring had; MEASURED 2026-11-14 recall_stopped: holding where it began left 59 move_mismatch rows at 1).
// The client's own end begins the end flash (graph 0x1A n1 onEnd -> n9, effect 0xBB, no place of its own) on the held mover,
// so the mover must be on the place before the client's end: a server that stood it there only in the last tick had the flash
// drawn where the hold began, 17 m from Tracer after two Blinks, and the owner's view there until the correction came (LIVE
// 2026-11-18 depth mark beside the held place). A correction at the begin re-runs the client's begin and its drawn trip back
// is lost (the view snapped to the place at once). So the body is held where it began for the hold's first half and on the
// place for its second: the one correction lands mid-hold under the drawn body, the trip plays, the flash is on Tracer (LIVE
// 2026-11-18 Tracer jump-Blink-Blink-Recall, grabs every 25 ms; with ping under the half's 0.45 s). A dash asked meanwhile is
// dropped (its one frame passes in the hold). The keeper cuts its ring at the rewind's end. A dash puts the body in one tick where the client's blink
// search lands for the dash action's configuration, or at its override point (blink.go).
//
// How far over the ground the feet may be when a rewind's hold ends is the table's (mover.rewind.stand_slack, rules).

// rewindAsk is a rewind the statescript asked for: the place it goes to and the seconds held.
type rewindAsk struct {
	at   [3]float64
	hold float64
}

// kit is what the mover keeps for the rewinds and dashes.
type kit struct {
	rewinds []rewindAsk
	dashes  []Blink
	travel  [3]float64 // displacement of a traced Blink in this step
	at      [3]float64 // the place a rewind stands the body on at its end
	start   [3]float64 // the place the body was at when the rewind began, where it is held
	left    int        // the ticks it still holds it
	half    int        // from when left is this many the body is held on the place
	carry   bool       // a dash's tick: no gravity
}

// Rewind holds the body where it is from its next tick for hold seconds and stands it on the place in the last of them.
func (m *Mover) Rewind(at [3]float64, hold float64) {
	m.kit.rewinds = append(m.kit.rewinds, rewindAsk{at: at, hold: hold})
}

// Dash puts the body on its next tick where the blink search finds for that configuration (blink.go).
func (m *Mover) Dash(b Blink) {
	if b.Distance > 0 || b.Override != nil {
		m.kit.dashes = append(m.kit.dashes, b)
	}
}

// BlinkTravel gives the actual displacement of a traced Blink for this command frame.
func (m *Mover) BlinkTravel(frame int) [3]float64 {
	if m.hasLast && int(m.last.Frame) == frame {
		return m.kit.travel
	}
	return [3]float64{}
}

// Rewinding reports whether a rewind holds the body.
func (m *Mover) Rewinding() bool { return m.kit.left > 0 }

// held begins a rewind asked for since the last tick, or goes on with one, and gives the place the body is pinned to after
// this tick's step (pin): where the rewind began for the hold's first half, the rewind's place for its second. A dash asked meanwhile is dropped. It
// reports whether a rewind holds the body this tick.
func (m *Mover) held(dt float64) ([3]float64, bool) {
	k := &m.kit
	if n := len(k.rewinds); n > 0 {
		r := k.rewinds[n-1]
		k.rewinds = nil
		k.at = [3]float64{quantise(f32(r.at[0])), quantise(f32(r.at[1])), quantise(f32(r.at[2]))}
		k.left = 1
		if r.hold > 0 {
			k.left = int(r.hold/dt + 0.5)
		}
		k.start = m.Position
		k.half = k.left / 2
		m.flags &^= jumpedFlag | fellFlag
		m.AirTicks, m.fall = 0, 0
		m.ledgeReset()
	}
	if k.left <= 0 {
		return [3]float64{}, false
	}
	k.left--
	k.dashes = nil
	if k.left <= k.half {
		return k.at, true
	}
	return k.start, true
}

// pin puts the body held by a rewind on its place after the tick's step: the client's rewinder tick writes the
// place and the facing of the state the step made, not its velocity, which goes on from the input
// (MEASURED 2026-11-14 recall_fwd: forward held through the hold, the client's velocity was one walk step from the server's
// each frame, -3.36 m/s, at the held place). The body is on no ground, and when the hold ends it falls from there unless it
// stands on the ground.
//
// The keeper's ring holds each state out of any frame: its tick turns a parented state into the world
// place through the parent, clears the link and writes the place,
// velocity and facing back through the setters. So the state the rewinder puts on the body
// names no parent: a recall from a carrier leaves it at once, with no carrier velocity added (no change of parent runs, the
// link is the entry's), and the next probe finds the ground at the place (reparent, attach 1). A server that kept the parent
// held it for the detach ticks and sent the owner the carrier's frame for a body standing at a world place.
func (m *Mover) pin(place [3]float64) {
	m.Position = place
	m.parent, m.parentSub = 0, 0
	m.parentWant, m.parentWantSub, m.parentWanted = 0, 0, 0
	m.leadOn = false
	m.landed, m.Walls = false, nil
	if m.body != nil {
		m.body.Teleport(contacts.V3{float32(m.Position[0]), float32(f32(m.Position[1] + m.lift())), float32(m.Position[2])})
	}
	if m.meet(0) && m.body != nil { // the objects round the place it is held at, which is not where the tick began
		m.body.SetObstacles(m.bodiesToMeet())
	}
	m.flags &^= jumpedFlag | fellFlag
	if !m.Rewinding() && !m.standsAt(m.r.standSlack) {
		m.flags |= fellFlag
	}
}

// standsAt reports whether ground lies within slack under the feet.
func (m *Mover) standsAt(slack float64) bool {
	x, y, z := m.Position[0], m.Position[1], m.Position[2]
	radius, _ := m.capsule(m.Crouched())
	hit, found := m.world.Ground(x, z, y+m.pogoNow()+m.spring+radius, y-slack, m.category)
	return found && hit.Normal[1] > m.slopeCos && hit.Surface&collision.NotGround == 0
}

// takeDash is the dash asked for since the last tick, the last of them.
func (m *Mover) takeDash() (Blink, bool) {
	k := &m.kit
	n := len(k.dashes)
	if n == 0 {
		return Blink{}, false
	}
	b := k.dashes[n-1]
	k.dashes = nil
	return b, true
}

// dashMove is a dash's move: the body put at the override point or where the blink search lands (no sweep: the client's
// controller sets the place), the walk's horizontal velocity kept, none upward. A body off the map (no world) is not
// moved.
func (m *Mover) dashMove(b Blink, command commands.Command, axes [2]float64) {
	at, ok := [3]float64{}, false
	switch {
	case b.Override != nil:
		at, ok = *b.Override, true
	case m.world != nil:
		at, ok = m.blinkTrace(b, command.Right, command.Forward, axes)
	}
	if ok {
		from := m.Position
		m.Position = [3]float64{quantise(f32(at[0])), quantise(f32(at[1])), quantise(f32(at[2]))}
		if b.Override == nil {
			m.kit.travel = sub3(m.Position, from)
		}
		m.engineBody().Teleport(contacts.V3{float32(m.Position[0]), float32(f32(m.Position[1] + m.lift())), float32(m.Position[2])})
	}
	m.Velocity = [3]float64{quantise(m.Velocity[0]), 0, quantise(m.Velocity[2])}
}

// sweep moves the capsule by displacement through the physics engine's character move with no gravity, spring or ground
// snap, passing through the other characters, and puts the feet where it ends. It returns how far the body got. The whole
// way is one move of the engine, so the map's objects it is given are those of the whole way (meet); they hold the ones round
// its end, for what the tick still asks there.
func (m *Mover) sweep(displacement [3]float64) float64 {
	body := m.engineBody()
	m.meet(vec.Length(displacement))
	body.SetObstacles(m.objectsToMeet()) // not through the map objects, as the client's move
	defer body.SetObstacles(m.bodiesToMeet())
	start := body.Position()
	result := body.Move(contacts.V3{float32(displacement[0]), float32(displacement[1]), float32(displacement[2])}, 0, m.r.rounds, true)
	m.SlidePlanes = result.Planes
	moved := [3]float64{
		float64(result.Position[0] - start[0]), float64(result.Position[1] - start[1]), float64(result.Position[2] - start[2]),
	}
	lift := m.lift()
	m.Position = [3]float64{
		quantise(float64(result.Position[0])), quantise(f32(float64(result.Position[1]) - lift)), quantise(float64(result.Position[2])),
	}
	body.Teleport(contacts.V3{float32(m.Position[0]), float32(f32(m.Position[1] + lift)), float32(m.Position[2])})
	return vec.Length(moved)
}
