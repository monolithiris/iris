// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/props"
)

// The parent frame. The client's mover makes the object its ground belongs to the body's parent when the object carries heroes
// (a truck, the payload cart, a platform), keeps the body's place in that object's frame and moves the body with it
// (docs/MAP-OBJECTS.md, "The parent frame of a rider"). The state it sends and compares says so: the parent's entity and the place and velocity in its
// frame. The server steps the body in the world; at the start of a tick it puts the body where the parent has taken it, and at the
// end it finds the parent again and keeps the place in its frame, which is what the correction writes. A move the statescript makes
// after the tick (a dash's step) is taken into that place as well (scriptMoved).

// Carrier is where the frame of a node of the object of an entity stands and how it is turned now (node 0: the entity's own frame), or
// with before a tick earlier; false when it is no object (it is gone).
type Carrier func(entity uint32, node uint32, before bool) (position [3]float64, rotation props.Quat, ok bool)

// SetCarrier gives the mover the objects that carry heroes; nil: none do.
func (m *Mover) SetCarrier(c Carrier) {
	m.carrier = c
	if c == nil {
		m.parent = 0
	}
}

// SetInherit gives the mover the share of a carrier's speed that a body on it takes over: the carrier's STUMovingPlatform
// m_inheritSurfaceVelocityFactor, by which the client multiplies the parent velocity. nil: all of it.
func (m *Mover) SetInherit(share func(entity uint32) float64) { m.inherit = share }

// inherited is a carrier's speed as the client's parent velocity (+0x350) has it (SetInherit). CODE: with the factor 0 the client looks
// for a carrier the carrier itself is parented to, and gives zero without one. shortcut: always zero; upgrade when a carrier with the
// factor 0 rides another here.
func (m *Mover) inherited(entity uint32, v [3]float64) [3]float64 {
	if m.inherit == nil {
		return v
	}
	share := m.inherit(entity)
	for k := range v {
		v[k] *= share
	}
	return v
}

// CarrierAt is where the frame of a node of the object of an entity stood at a time (seconds of the clients' frame clock: a frame's
// number times its quantum) as a client poses it from the records it was sent; false when it has none then (an object the client
// does not place from records).
type CarrierAt func(entity uint32, node uint32, at float64) (position [3]float64, rotation props.Quat, ok bool)

// SetCarrierAt gives the mover the poses the clients sample the carrying objects at; nil: none, and the ground probe starts as the
// carry has it (probe).
func (m *Mover) SetCarrierAt(c CarrierAt) {
	m.carrierAt = c
	if c == nil {
		m.lead, m.leadOn = [3]float64{}, false
	}
}

// carrierLead is how far the carrier takes the body over a step, as the client's step works it out after its ground probe and
// before its move, for the next step's probe: the body's
// place in the frame of the link the probe named, posed at the step's time and at one step before it, the difference over the
// step's seconds a velocity v, and the next probe starts s * v from the feet. The step's time is the frame's less the
// command's view delay (as obstaclesFor's poses), and s the step's seconds (the float of its microseconds times 1e-6). After
// glorp-doom's mover.carrierLead. MEASURED there (run 2026-11-03 12:39, Dorado's cart on its climb, the client's own predictions
// after each reset, DIVEREC h against the record it was reset to; TestARiderOnACartClimbingProbesWhereTheCartTakesHim): with
// the cart posed as each record's place on the 1/256 grid and its turn, blended at the step's time as a client samples its
// records, 408 of 672 steps on the climb come out bit for bit (73 before), 843 of 907 on the flat (790) and 114 of 143 on the
// descent (106). No lead (the carry's, probe) where the carrier is none the client places from records (CarrierAt false).
// shortcut: the rest miss by about 2 ms of step time a frame that Extra does not carry; upgrade when the client's per-frame time
// is read.
func (m *Mover) carrierLead(command commands.Command, s *tickState) {
	m.lead, m.leadOn = [3]float64{}, false
	if m.carrierAt == nil || m.carrier == nil || !s.hasGround || s.ground.Owner == 0 {
		return
	}
	m.delayRead = true
	link, sub := s.ground.Owner, uint32(s.ground.Part)
	local := m.local
	if link != m.parent || sub != m.parentSub { // the change of parent takes the place into the new frame
		at, rotation, ok := m.carrier(link, sub, false)
		if !ok {
			return
		}
		local = rotateBy(rotation, [3]float64{m.Position[0] - at[0], m.Position[1] - at[1], m.Position[2] - at[2]}, true)
	}
	quanta := int64(m.quantaUS)
	seconds := float32(quanta) * float32(1e-6)
	at := float64(int64(command.Frame)*quanta)*1e-6 - float64(command.StepDelay(int(quanta)))
	now, ok := m.carriedAt(link, sub, at, local)
	before, ok2 := m.carriedAt(link, sub, at-float64(seconds), local)
	if !ok || !ok2 {
		return
	}
	for k := range m.lead {
		velocity := float32(float32(now[k])-float32(before[k])) / seconds
		m.lead[k] = float64(seconds * velocity)
	}
	m.lead = m.inherited(link, m.lead)
	m.leadOn = true
}

// carriedAt is where a place in the frame of a node of a carrier stood at a time (CarrierAt).
func (m *Mover) carriedAt(entity, node uint32, at float64, local [3]float64) ([3]float64, bool) {
	position, rotation, ok := m.carrierAt(entity, node, at)
	if !ok {
		return position, false
	}
	turned := rotateBy(rotation, local, false)
	return [3]float64{position[0] + turned[0], position[1] + turned[1], position[2] + turned[2]}, true
}

// Parent is the entity the body stands on and is carried by; 0 for none.
func (m *Mover) Parent() uint32 { return m.parent }

// ParentSub is the node of the parent the body stands on (0: the entity's own frame).
func (m *Mover) ParentSub() uint32 { return m.parentSub }

// Local is the body's place in its parent's frame (the rider frame the client predicts and compares); meaningless with no parent.
func (m *Mover) Local() [3]float64 { return m.local }

// carry finds how far the body's parent has taken it since the last tick (carryShift), which the tick's move sweeps with the body's own
// displacement, and notes the velocity that gave the body. The client does not put the body there: its default ground phase (
// skipped when a modifier's +0x40 replaces it: the pull's, the flight's) has write the place the parent's
// frame holds now less where the body stands into the ground record (+0x20; zero when the probe's ground is not the parent), and the
// character move adds it to ((up * spring speed) + v) * dt before its one sweep,
// so a wall stops a carried body. A modifier that moves the body itself moves with the zero vector
// instead: no carry in that tick, the place it starts from not carried either.
//
// The carrier moves once a tick of the match and the body once a command, and the two do not keep step: two commands come in one
// tick and none in the next whenever the client's clock and the server's drift past each other. So the velocity is the carrier's
// own: the way it took the body over the match's ticks since the body was last carried. Measured from command to command it was
// none at the second command of a tick and twice the carrier's speed after a tick without one, and a body that left the carrier
// at such a command kept that. tick 0 is a mover that is given no tick (a wreck's): it measures from step to step.
func (m *Mover) carry(dt float64, tick int) {
	since := 1
	if tick != 0 {
		since, m.carriedTick = tick-m.carriedTick, tick
	}
	if m.parent != m.velocityOf {
		m.carrierVelocity, m.velocityOf = [3]float64{}, m.parent // another carrier's speed is not this one's
	}
	m.carryShift = [3]float64{}
	if m.parent == 0 {
		return
	}
	at, rotation, ok := m.carrier(m.parent, m.parentSub, false)
	if !ok {
		m.parent, m.velocityOf, m.carrierVelocity = 0, 0, [3]float64{}
		return
	}
	// CODE: the state's place is in the parent's frame and the grid is the frame's; the body stands at
	// the matrix times that place in float32, off the world's grid. MEASURED (s64 step oracle, Lijiang spawn-door leaf
	// 800008DD:137): the place put on the world's grid here and the local place taken from it unrounded left the walk on the leaf
	// 1 to 3 local grid steps off the client's after each step, whose own step is the same (-1, 86, -28)/1024 every tick.
	m.placed = fromFrame(at, rotation, m.local)
	for k := range m.placed {
		m.carryShift[k] = m.placed[k] - m.Position[k]
	}
	if dt > 0 && since > 0 { // since 0: another command of the same tick, in which the carrier has not moved: its speed is what the first found
		if m.parentSub != 0 {
			m.carrierVelocity = m.parentVelocity(m.parent, dt)
		} else {
			for k := range m.carrierVelocity {
				m.carrierVelocity[k] = m.carryShift[k] / (dt * float64(since))
			}
			m.carrierVelocity = m.inherited(m.parent, m.carrierVelocity)
		}
	}
}

// The client's change of parent has no wait and no air test: the step hands it the probe's ground record and it changes the
// link on the first step whose record differs, in the air as well (mover.parent.attach 1 and mover.parent.in_air are CODE). That
// record is the step's own probe BEFORE the move: the step calls the probe, the carry record
// and the change of parent ahead of the ground phase
// and the move, and probes no more after the move. So a body takes the parent its place at the tick's
// start stands on, one tick after the place is reached: a probe after the move (as this server had) boarded a tick early, and on a
// ledge (Lijiang's spawn door leaf 800008DD:137 beside the sloped door step, stock replay s35 frames 4622-4673) boarded every landing
// the client did not (86 move mismatches -> 64, stock run 20261107-171011). The give-up has no hold either (mover.parent.detach 1,
// CODE): the former 2 kept the body on the Lijiang spawn-door leaf a tick past the stock client (s64 step oracle, runs
// 20261108-023757 and 20261107-215854), and on the runs with the door's animation layer sent (20261108-044920, -045048) 1 and 2 agree alike.
// The change of parent leaves the spring (+0x2C, +0x30, +0x3C) as it is: and its, and write the
// link, the frame flag +0x14D7 and the velocity alone, and the spring step counts no ticks since a change (CODE; the server's
// former clear three ticks after each change, MEASURED on lifts and cars, made Lijiang's door leaf mismatch at frame 4389 of s35).

// reparent finds the body's parent after the tick's move, from the step's probe record (stepGround) when the step probed, else from a
// probe where the body stands now (a statescript move after the tick: scriptMoved), and keeps its place in that frame.
func (m *Mover) reparent(dt float64) {
	if m.carrier == nil {
		return
	}
	before, beforeSub, held := m.parent, m.parentSub, m.Position == m.placed
	// CODE: the step calls each modifier's +0x40 and, when any returns 1 (the flight's, class
	// 13's, the pull's), jumps to past, the probe, the carry record, the change
	// of parent and the ground phase; the step probes no more after the move. So such a tick keeps the link its
	// modifier left (none, for the flight and class 13): no probe after the move boards a carrier. A statescript move after the
	// tick (relinkNow) is not the step's and still relinks.
	if m.groundReplaced && !m.relinkNow {
		m.stepProbed = false
		if m.parent != 0 {
			if at, rotation, ok := m.carrier(m.parent, m.parentSub, false); ok {
				m.local = quantised(frameOf(at, rotation, m.Position))
				m.localVelocity = rotateBy(rotation, m.Velocity, true)
			}
		}
		return
	}
	want, wantSub := uint32(0), uint32(0)
	if m.flags&m.r.inAir == 0 || m.r.parentInAir {
		stepped := m.stepProbed && !m.relinkNow
		ground, ok := m.stepGround, m.stepGroundOK
		if !stepped || !m.peek.pure { // a look-ahead's step leaves it out: no one asks Underfoot before the next probe or the restore
			probed, found, _ := m.probeFor(dt, !stepped) // also what Underfoot answers after the tick (the kill volumes' face)
			if !stepped {
				ground, ok = probed, found
			}
		}
		if ok && ground.Owner != 0 {
			want, wantSub = ground.Owner, uint32(ground.Part)
		}
	}
	m.stepProbed = false
	// The sub-index names the bone of the parent the ground part hangs on, and the frame the place is kept in is that bone's matrix (a car's
	// body bone is 0.8 m above its origin, the payload cart's 0.76 m: measured against the client's own mover, which holds the local place
	// relative to the bone to the millimetre; the lifts' bone is the origin and agreed all along).
	if want != before || wantSub != beforeSub {
		if want == m.parentWant && wantSub == m.parentWantSub {
			m.parentWanted++
		} else {
			m.parentWant, m.parentWantSub, m.parentWanted = want, wantSub, 1
		}
		need := m.r.attachTicks
		if want == 0 && !m.relinkNow {
			need = m.r.detach
		}
		if m.parentWanted < need {
			want, wantSub = before, beforeSub
		}
	} else {
		m.parentWant, m.parentWantSub, m.parentWanted = want, wantSub, 0
	}
	// The client's change of parent runs on every link change, to none, from none or from one carrier to another: it refreshes the
	// parent velocity of the state, takes the state out of the old frame (: the velocity
	// read back plus the old parent's velocity, through the setter), stores the new link, refreshes the parent velocity for it and puts the
	// state into the new frame. The owner's state carries the world-frame
	// flag (correction.WorldFrameFlag), with which the getter and setter pass the velocity through, so the body leaves a
	// carrier with the carrier's velocity added and boards one with that one's taken off: its velocity in the frame is the world's less the
	// carrier's, as the server's (the carry moves it with the carrier). A jump from a rising lift goes higher by the lift's speed, a step off
	// a moving platform goes on, and a body that lands on one (or is parented in the air above it) comes in at its speed relative to it.
	// CODE. The parent velocity is
	// the speed of the carrier's root under the attached point, with the node under the body held (parentVelocity): CLIENT, not the code's
	// whole reading (gap-carrier-parenting). takes the place at the tick less the place a tick before over the tick, or a fixed
	// value when the parent has no such record.
	changed := want != before || wantSub != beforeSub
	taken := m.relinked && want == m.relinkedTo && wantSub == m.relinkedSub // relinkVelocity took it before the move
	if changed && before != 0 && !taken {
		for k := range m.Velocity {
			m.Velocity[k] += m.carrierVelocity[k]
		}
	}
	m.parent, m.parentSub = 0, 0
	if want == 0 {
		return
	}
	at, rotation, found := m.carrier(want, wantSub, false)
	if !found {
		return
	}
	m.parent, m.parentSub = want, wantSub
	if changed && !taken {
		v := m.parentVelocity(want, dt)
		for k := range m.Velocity {
			m.Velocity[k] -= v[k]
		}
	}
	if before == m.parent && beforeSub == m.parentSub && held {
		m.localVelocity = rotateBy(rotation, m.Velocity, true)
		return // the body did not move in its frame: the place stays as it was, not rounded again
	}
	// The place taken into the frame is the move's own, before the grid: CODE, the step changes the parent ahead
	// of the move and puts the state on the grid only after it, so the state's place is in the frame when it is
	// rounded and the grid is the frame's, not the world's. MEASURED with the step oracle (s62, Lijiang leaf 800008DD:137): boarding
	// from the rounded world place left the local place 0.4-0.7 mm off the client's at frames 4239-4281 (run 20261107-215854) and
	// 4418 (-213927); from the move's own place all agree. A place moved since the move (a dash, a teleport) has no such place.
	place := m.Position
	if quantised(m.offGrid) == m.Position {
		place = m.offGrid
	}
	if changed { // boarding: the place goes into the node's posed frame (boardingRotation), read back in the bind frame after
		rotation = m.boardingRotation(want, wantSub, rotation)
	}
	m.local = quantised(frameOf(at, rotation, place)) // into the frame and on its grid
	m.localVelocity = rotateBy(rotation, m.Velocity, true)
}

// relinkVelocity is the velocity side of the client's change of parent, which the step runs after its probe and ahead of the ground
// phase and the move: a body leaving a carrier takes the carrier's velocity and a body
// boarding one has that one's taken off, so the move's ground friction of that step already works on the new velocity.
// reparent takes the frame and the place after the move, and leaves the velocity to this. MEASURED (dm3 run 20261126-154419,
// OW174_PVPROBE): at the boarding of Volskaya's platform 0x800001DB at frame 4838 the client's parent velocity
// was the platform's whole speed, 4.53 m/s, and its velocity after the step 0.75 of it (-3.42); with the change after the move the
// server kept the whole -4.54 for that step, and the place in the frame stood one tick of relative motion (4.3 cm) from the client's.
// A wait (mover.parent.attach or detach over 1) or a link that follows the air (mover.parent.in_air off) is left to reparent.
func (m *Mover) relinkVelocity(dt float64, ground collision.Ground, ok bool) {
	if m.carrier == nil || m.relinkNow || !m.r.parentInAir {
		return
	}
	want, wantSub := uint32(0), uint32(0)
	if ok && ground.Owner != 0 {
		want, wantSub = ground.Owner, uint32(ground.Part)
	}
	if want == m.parent && wantSub == m.parentSub {
		return
	}
	need := m.r.attachTicks
	if want == 0 {
		need = m.r.detach
	}
	if need > 1 {
		return
	}
	if want != 0 {
		if _, _, found := m.carrier(want, wantSub, false); !found {
			return // reparent finds no frame either and leaves the body in the world
		}
	}
	if m.parent != 0 {
		for k := range m.Velocity {
			m.Velocity[k] += m.carrierVelocity[k]
		}
	}
	if want != 0 {
		v := m.parentVelocity(want, dt)
		for k := range m.Velocity {
			m.Velocity[k] -= v[k]
		}
		// The new parent carries the body in the step that boards it: the move sweeps the frame's motion over the tick at the
		// body's place (carry). MEASURED (same boarding): the client's place in the frame after the step was the server's former
		// one (no carry, no relative velocity) moved by both, 20.5 mm against 21.3 mm worked out; the relative velocity alone
		// gave 64.6 mm the other way.
		if at, rotation, ok := m.carrier(want, wantSub, false); ok {
			shift := m.frameVelocity(want, wantSub, at, rotation, dt)
			for k := range m.carryShift {
				m.carryShift[k] = shift[k] * dt
			}
		}
	}
	m.relinked, m.relinkedTo, m.relinkedSub = true, want, wantSub
}

// boardingRotation is the rotation the place of a body that boards a part hung on a node is taken into its frame with: the posed
// rotation of the part's collision body (contacts.StaticShape.Body), not the bind one the place is read back with (carrierPose, s39).
// CODE: the probe's ground record converts the hit point into the frame of the hit entity's node with
// (inverse matrix, then the point), and the bone matrix hook logged that call (stack C344B0 BBD765 C3A55D
// C39F08) with the posed rows only (131 of 131, run 20261107-153453), where the probe's start had the
// bind rows (102 of 102). MEASURED (same run, frames 4078-4100): landing on the swinging leaf of Lijiang door 800008DD node 137 the
// client's place along the hinge equals the server's world place in either frame (0.062 vs 0.062), but its place across the hinge
// is +0.115 where the bind frame gives -0.952: turned about the hinge, as the posed frame turns it. INFERRED that the mover takes its
// new local place from that record (the consumer of the record is not read); the place is the position's, not the hit point's.
func (m *Mover) boardingRotation(owner, node uint32, bind props.Quat) props.Quat {
	for _, s := range m.groundShapes() {
		if s.Body != nil && s.Owner == owner && s.Node == node {
			return props.Quat(*s.Body)
		}
	}
	return bind
}

// parentVelocity is the client's parent velocity (+0x350): how fast the carrier's root takes the body's place along, without the motion of
// the node under the body. CLIENT run 20261103-025316-l_side2 (correction off, the client's own place): off Ice Wall's column, a made entity
// whose root stands and whose bone rises at 23 m/s, it tops 0.11 m over the place it left at and falls; run 20261103-024351-l_move row 13116
// has its velocity -0.28 on the first frame off, where the node's speed made the server's 18.46 and the correction threw the client 14 m
// up. HYPOTHESIS that a door's leaf and any other node go the same way: only the column was seen; the rewind reads the
// place through, is not read as far as the nodes.
func (m *Mover) parentVelocity(entity uint32, dt float64) [3]float64 {
	root, rotation, ok := m.carrier(entity, 0, false)
	if !ok {
		return [3]float64{}
	}
	return m.inherited(entity, m.frameVelocity(entity, 0, root, rotation, dt))
}

// frameVelocity is how fast the body's place, held in the frame of a node of a carrier, was moving over the last tick: the place now less
// where that frame had it a tick ago, over the tick. Zero for a carrier that does not say where it stood.
func (m *Mover) frameVelocity(entity, node uint32, at [3]float64, rotation props.Quat, dt float64) [3]float64 {
	was, wasRotation, ok := m.carrier(entity, node, true)
	if !ok || dt <= 0 {
		return [3]float64{}
	}
	local := rotateBy(rotation, [3]float64{m.Position[0] - at[0], m.Position[1] - at[1], m.Position[2] - at[2]}, true)
	then := rotateBy(wasRotation, local, false)
	var v [3]float64
	for k := range v {
		v[k] = (m.Position[k] - (was[k] + then[k])) / dt
	}
	return v
}

// scriptMoved takes a move the statescript made after the tick (Relocate, Slide) into the frame's state, the one that goes to the
// owner, and into the parent's frame.
//
// The move does not change the parent. The client changes the link in the mover's step alone, when the step's ground probe names
// another entity or sub-index than the state has; a place written while the state
// has a link is kept in that frame (INFERRED from the same notes: the state's place is read and written through the parent's matrix,
// and a statescript's MoveTo moves the body in the step). So the body keeps its parent, and its place in the parent's frame is
// worked out again from where it stands now: the state then names the parent with the new place, as the client's does. With the
// old place left there, the next tick's carry put the body back where it had stood on the carrier: a dash from the cart, a lift
// or a platform was undone, and the owner was sent the parent with the place before the move.
//
// A move that takes the body off the carrier ends the parent at once: the probe at the new place no longer names it, so reparent
// gives the parent up and adds the carrier's velocity, once, with no detach wait. After a move
// along the carrier's deck the probe still names it, and the body rides on from its new place.
func (m *Mover) scriptMoved() {
	if m.parent != 0 {
		if _, _, ok := m.carrier(m.parent, m.parentSub, false); ok {
			// The client changes the link on the first step whose probe names other ground (gives no carry for it, flag +0x3B
			// for another entity, and relinks; to none as well). The detach ticks stand for its probe still meeting the
			// parent at the edge a body walked off; a body moved away by the statescript has no such edge, so the probe at its new
			// place decides at once and the old parent does not carry it in the next tick.
			m.relinkNow = true
			m.reparent(float64(m.quantaUS) * 1e-6)
			m.relinkNow = false
		} else {
			m.parent, m.parentSub = 0, 0 // the carrier is gone, as carry finds it
		}
	}
	if n := len(m.history); n > 0 {
		s := &m.history[n-1]
		s.Position, s.Velocity = m.Position, m.Velocity
		s.Parent, s.ParentSub, s.Local, s.LocalVelocity = m.parent, m.parentSub, m.local, m.localVelocity
	}
}

// HeldOn says the tick's state names the parent an Attach holds the body on, with its place in that frame and no velocity, as the
// client's type-8 modifier writes its state. The body's
// world place is Relocate's. It writes the state alone: the link the mover's own step keeps is the probe's. Without it the owner
// was sent no parent for a held body, and each state it took sent its next step through the branch for a parent that differs
// (state +0x360 != the modifier's), which puts the body back at the Attach's offset.
// With faced (a yaw field, +0x5A, off the kept-place path, +0x5B) the modifier's facing step writes its turned
// state to the mover's and ORs attachedFlag in, and the held step's air tick is not counted: LIVE
// 2026-11-13, D.Va's pilot: client air ticks one behind and flags 01100008 against 01000008 on every held frame; the
// RIP-Tire (kept, no yaw) had no on its client. Which code skips the air tick is not read.
func (m *Mover) HeldOn(parent, sub uint32, local [3]float64, faced bool) {
	n := len(m.history)
	if n == 0 {
		return
	}
	s := &m.history[n-1]
	s.Parent, s.ParentSub, s.Local, s.LocalVelocity = parent, sub, local, [3]float64{}
	follows := n > 1 && m.history[n-2].Frame == s.Frame-1
	if faced {
		s.Flags |= attachedFlag
		if follows {
			m.AirTicks, s.AirTicks = m.history[n-2].AirTicks, m.history[n-2].AirTicks
		}
	}
	if !follows || m.heldAt != s.Frame-1 {
		m.heldFrom = s.Frame
	}
	m.heldAt = s.Frame
}

// HeldFrom is the first frame of the hold the newest state is in, false when an Attach did not hold it.
func (m *Mover) HeldFrom() (int, bool) {
	n := len(m.history)
	if n == 0 || m.heldAt != m.history[n-1].Frame {
		return 0, false
	}
	return m.heldFrom, true
}

// rotateBy turns v by a rotation (x y z w), or back.
func rotateBy(q props.Quat, v [3]float64, inverse bool) [3]float64 {
	x, y, z, w := float64(q[0]), float64(q[1]), float64(q[2]), float64(q[3])
	if inverse {
		x, y, z = -x, -y, -z
	}
	cx, cy, cz := y*v[2]-z*v[1], z*v[0]-x*v[2], x*v[1]-y*v[0]
	dx, dy, dz := y*cz-z*cy, z*cx-x*cz, x*cy-y*cx
	return [3]float64{v[0] + 2*(w*cx+dx), v[1] + 2*(w*cy+dy), v[2] + 2*(w*cz+dz)}
}

// frameRows are the rows of the frame's matrix in float32: the axes the rotation turns x, y and z to.
func frameRows(rotation props.Quat) [3][3]float64 {
	var rows [3][3]float64
	for k := range rows {
		var e [3]float64
		e[k] = 1
		r := rotateBy(rotation, e, false)
		rows[k] = [3]float64{f32(r[0]), f32(r[1]), f32(r[2])}
	}
	return rows
}

// fromFrame is a place in the frame taken to the world as the client does, in float32: (y row1 + x row0) + z row2 + origin.
func fromFrame(at [3]float64, rotation props.Quat, p [3]float64) [3]float64 {
	rows := frameRows(rotation)
	x, y, z := f32(p[0]), f32(p[1]), f32(p[2])
	var out [3]float64
	for k := range out {
		out[k] = f32(f32(f32(f32(y*rows[1][k])+f32(x*rows[0][k]))+f32(z*rows[2][k])) + f32(at[k]))
	}
	return out
}

// frameOf is a world place taken into the frame as the client does, in float32: the matrix inverted (the
// rotation's transpose and the origin turned back, (y col1 + x col0) + z col2, negated), then (y inv1 + x inv0) + z inv2 + inv3.
func frameOf(at [3]float64, rotation props.Quat, p [3]float64) [3]float64 {
	rows := frameRows(rotation)
	var inv [3][3]float64
	for i := range inv {
		for k := range inv[i] {
			inv[i][k] = rows[k][i]
		}
	}
	tx, ty, tz := f32(at[0]), f32(at[1]), f32(at[2])
	var origin [3]float64
	for k := range origin {
		origin[k] = -f32(f32(f32(ty*inv[1][k])+f32(tx*inv[0][k])) + f32(tz*inv[2][k]))
	}
	x, y, z := f32(p[0]), f32(p[1]), f32(p[2])
	var out [3]float64
	for k := range out {
		out[k] = f32(f32(f32(f32(y*inv[1][k])+f32(x*inv[0][k]))+f32(z*inv[2][k])) + origin[k])
	}
	return out
}
