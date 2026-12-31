// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/eventlog"
)

// Step runs one tick per command frame. Frames that never arrived are run first: the client ran them, most likely
// too, with the last command again, and with its throttles and buttons let go from the 33rd on. The frames the client's own clock
// skipped are not run: a command whose Follows is the last frame run here says so, and its client went over the gap in one step.
func (m *Mover) Step(command commands.Command, seconds float64, tick int) {
	m.kit.travel = [3]float64{}
	last, hasLast := m.last, m.hasLast
	if m.unstepped {
		hasLast, m.unstepped = false, false // the frames since were not this body's to run (Unstepped)
	}
	if hasLast && command.Follows != last.Frame {
		gap := int64(command.Frame) - int64(last.Frame)
		if 1 < gap && gap <= 2*repeat {
			for frame := int64(last.Frame) + 1; frame < int64(command.Frame); frame++ {
				if frame-int64(last.Frame) > repeat {
					last = commands.Command{Frame: last.Frame, Yaw: last.Yaw, Pitch: last.Pitch, Subframe: commands.NoSubframe}
				}
				c := last
				c.Frame = uint32(frame)
				m.tick(c, seconds, tick)
			}
		}
	}
	if hasLast {
		if next := int(last.Frame) + 1; int(command.Frame) > next && !m.filled(&last, command) {
			m.startAtTick(next, int(command.Frame))
		}
	}
	m.last, m.hasLast = command, true
	m.tick(command, seconds, tick)
}

// Unstepped says the commands since the last one were never this body's: the player's controls were on another body. Its next
// Step is no frame jump, so it neither runs the frames between on the old keys nor moves a mod's window to the new frame:
// a mod that started on the frame after the last step would have its whole window, and its end, carried forward by the time
// the controls were away (Junkrat kept in place after his RIP-Tire for as long as he had driven it).
func (m *Mover) Unstepped() { m.unstepped = true }

// filled reports whether Step ran the frames between last and command.
func (m *Mover) filled(last *commands.Command, command commands.Command) bool {
	gap := int64(command.Frame) - int64(last.Frame)
	return command.Follows != last.Frame && 1 < gap && gap <= 2*repeat
}

// startAtTick moves the mods and velocity entries that start at frame next, the one after the last tick, to start at frame
// instead, their windows with them: over a command whose frame jumped and whose frames between were not run, the client's
// mover runs them at its first tick after the jump. MEASURED (the 2026-10-18 20:42 session, the client's frames 7612 -> 7617):
// an ability that pulses its fall mods every update (vertical speed set to -98, the air control off), which the client gives
// for the script's frame + 1 to + 2, fell 98 m/s * 16 ms with no sideways speed at the
// client's tick of 7617, where mods that had ended at 7614 let the body take air control and fall at 95.29 m/s, 4.4 cm above
// the client's. How the client's frame bounds meet its jumped tick is UNKNOWN (its command frame list is renumbered from the
// jumped frame at, the lead). After commit 52ef4804.
func (m *Mover) startAtTick(next, frame int) {
	for _, list := range [2]map[ModKey]*Mod{m.mods, m.components} {
		for _, mod := range list {
			if mod.Start == next {
				mod.Start = frame
				if mod.HasEnd {
					mod.End += frame - next
				}
			}
		}
	}
	shift := func(e *VelocityEntry) {
		if e.Start == next {
			e.Start = frame
			if e.End != openEnd {
				e.End += frame - next
			}
		}
	}
	for i := range m.pushes {
		shift(&m.pushes[i])
	}
	for _, e := range m.statePushes {
		shift(e)
	}
}

// tickState is what one tick of Step works from: the command as the mods shaped it and what the ground phase found.
type tickState struct {
	frame                  int
	dt                     float64
	right, forward         float64
	rightByte, forwardByte int
	jump, crouch           bool
	flyDown                bool       // the crouch button through the mods of its intent (0x15), as the free flight reads it
	axes                   [2]float64 // forward (x, z); right is (-cos, sin)
	start                  [3]float64 // the feet height, the pogo height and the spring offset at the tick's start
	ground                 collision.Ground
	hasGround              bool
}

func (m *Mover) tick(command commands.Command, dt float64, tick int) {
	frame := int(command.Frame)
	m.quantaUS = int(math.RoundToEven(dt * 1e6))
	command = m.lockedCommand(command, frame)
	m.carry(dt, tick)
	m.stepProbed, m.groundReplaced, m.relinked = false, false, false
	m.pullHang(frame) // the pull's and the rope's modifiers come and go at the tick's start (pull.go, rope.go)
	m.ropeHang(frame)
	active := m.beginTick(command, dt, frame)
	s := m.readCommand(command, active, dt, frame)
	if m.pullOn() {
		m.carryShift = [3]float64{} // the pull's ground phase replaces the one that carries (carry)
		m.leadOn = false            // and probes no link (carrierLead)
		m.pullTick(&s, tick)
		return
	}
	// A rewind's hold: the step runs and the body is pinned on the held place after it (pin). The client's rewinder tick
	// writes the held state from a copy of the step's with the link cleared, then the place
	// and facing, and stores it, so the held state names no parent, also over a carrier, and the
	// first step after the hold links the ground its probe meets (attach 1).
	place, holding := m.held(dt)
	if holding && m.kit.left == m.kit.half && m.kit.at != m.kit.start {
		eventlog.RewindLanding(int(command.Frame)) // the hold goes to its landing: the desync judge leaves out that correction
	}
	wasCrouched := m.Crouched()
	m.landed = false
	m.groundPhase(&s, active, wasCrouched)
	m.carrierLead(command, &s)
	dash, dashing := m.takeDash()
	if dashing {
		m.carryShift = [3]float64{} // the blink's own move passes the zero vector for the ground's motion (carry)
	}
	m.kit.carry = dashing
	// The spring runs before the thrusts' velocity phase (CODE: the step calls the spring, after
	// the modifiers' +80 slot, and the modifiers' +88 slot after it, where the thrust's phase sits), so a
	// body the ground phase landed has its feet put on the ground before a thrust
	// lifts it off again: a hover over a slope whose probe meets the ground above the feet keeps them on it (after
	// commit 99e77b09).
	var groundForSpring *collision.Ground
	if m.flags&m.r.inAir == 0 && s.hasGround {
		groundForSpring = &s.ground
	}
	if m.TopDown() { // class 13's phase 3 takes the ground snap and the spring (topdown.go)
		m.topDownSpring()
	} else {
		m.springStep(f32(dt), groundForSpring, s.start)
	}
	m.thrustPhase(s.frame, dt)
	grounded, normal := m.velocityPhase(&s)
	m.pushPhase(s.frame)
	m.kit.carry = false
	m.endVelocityAbilities(dt, grounded, s.jump)
	m.takeThrottles(&s, tick)
	if dashing {
		m.dashMove(dash, command, s.axes)
	} else {
		m.fallAfter(m.move(dt, normal))
	}
	m.reparent(dt)
	if holding {
		m.pin(place)
	}
	m.noteStanding()
	m.noteOutOfWorld()
	m.keepSnapshot(frame)
}

// takeThrottles keeps the throttles the move read as the state does, and the tick and frame of the last command that had any.
func (m *Mover) takeThrottles(s *tickState, tick int) {
	m.throttles = [2]int{s.rightByte, s.forwardByte}
	if s.rightByte != 0 || s.forwardByte != 0 {
		m.inputThrottles = m.throttles
		m.inputTick, m.hasInputTick = tick, true
		m.inputFrame, m.hasInputFrame = s.frame, true
	}
}

// keepSnapshot adds the state after the tick of command frame frame to the history.
func (m *Mover) keepSnapshot(frame int) {
	if n := len(m.history); n == cap(m.history) && n >= m.r.history { // the list moves on in its room: back to the room's front
		if m.historyRoom == nil {
			m.historyRoom = make([]Snapshot, 0, 2*m.r.history)
		}
		m.history = append(m.historyRoom[:0], m.history[n-m.r.history+1:]...)
	}
	m.history = append(m.history, m.Snapshot(frame))
	if len(m.history) > m.r.history {
		m.history = m.history[len(m.history)-m.r.history:]
	}
}

// beginTick sets the mover's values under the mods of the tick, tells the engine where the other bodies are, takes the
// aim and runs the abilities that act at the start (a flight). It returns the mods in force.
func (m *Mover) beginTick(command commands.Command, dt float64, frame int) []*Mod {
	m.beginKnock(frame) // a push hangs its mod, which acts on its own tick (knock.go)
	var active []*Mod
	for _, mod := range m.mods {
		if mod.acts(frame) {
			active = append(active, mod)
		}
	}
	sortedMods(active)
	m.base = m.baseAt(frame)
	m.values = m.r.capped(m.r.modded(m.base, active), m.base)
	m.setRank(active)
	m.speedScale = max(0, intent(active, modSpeed, 1))
	m.knockScale = max(0, intent(active, knockScaleMod, 1))
	m.timeScale = min(max(0, intent(active, timeScaleMod, 1)), m.r.timeScale)
	if !m.peekMeets() {
		if m.objects != nil {
			m.ask(objectsNear) // every tick: which objects stand, and where, changes from one to the next
		}
		if len(m.obstacles) > 0 || len(m.near) > 0 || m.body != nil { // the body is made when first used: not earlier for a mover with no one to meet
			m.engineBody().SetObstacles(m.bodiesToMeet())
		}
	}
	m.aim(command, active, dt, frame)
	m.beginAbilities(dt, command)
	return active
}

// readCommand is the command's throttles (shaped by the mods), jump and crouch, the facing, and the state the tick
// started from.
func (m *Mover) readCommand(command commands.Command, active []*Mod, dt float64, frame int) tickState {
	s := tickState{frame: frame, dt: dt}
	right, forward := m.pushedThrottles(commandThrottle(command.Right), commandThrottle(command.Forward), frame)
	s.right, s.forward = shapeThrottles(active, right, forward)
	s.right, s.forward = m.steerThrottles(s.right, s.forward, frame)
	// The state keeps the throttles the move reads, as shaped and steered, not the command's (CODE: the context's +0x80 and
	// +0x84 take the command's s8 / 127 and, its shaping writes them back and
	// and its steering and, and the move stores those, stateByte).
	s.rightByte, s.forwardByte = stateByte(s.right), stateByte(s.forward)
	jumpIntent := 0.0
	if command.Buttons&commands.Jump != 0 {
		jumpIntent = 1.0
	}
	s.jump = intent(active, JumpIntent, jumpIntent) > 0.5
	s.crouch = command.Buttons&commands.Crouch != 0
	if s.crouch {
		s.flyDown = intent(active, CrouchIntent, 1) > 0.5
	} else {
		s.flyDown = intent(active, CrouchIntent, 0) > 0.5
	}
	if s.crouch && !m.Crouched() && m.hasCrouchEnd {
		s.crouch = float64(frame-m.crouchEnd)*dt >= m.r.crouchAgain
	}
	// the start as the parent has taken it (carry): the ground the spring sees next rose with the body, so a carried tick is no step up.
	// CLIENT, run 20261103-021741-l_stand, frames 8336..8341 on Ice Wall's rising pillar: its place in the bone's frame stays 0.0156 and
	// its spring speed goes 1.64, 1.23 as this one's (1.62, 1.22). Without it the spring kicked, she climbed 0.52 m in that frame, and a
	// slipped command left the carrier with its 38 m/s. HYPOTHESIS: from the second step on the client's offset grows on (0.49 to 0.57,
	// speed to -3.4) where this one settles: not read; the place agrees all the same.
	s.start = [3]float64{f32(m.Position[1] + m.carryShift[1]), m.pogoNow(), m.spring}
	angle := float64(m.Yaw) * turn
	s.axes = [2]float64{math.Sin(angle), math.Cos(angle)}
	return s
}

// groundPhase hangs and takes down the wall's and the ledge's controllers, finds the ground (a climb's wall, else the probe's) and then makes
// the land, fall, jump and crouch transitions.
func (m *Mover) groundPhase(s *tickState, active []*Mod, wasCrouched bool) {
	if m.Flying() { // the free flight's ground phase takes the tick's: no probe, landing, jump or crouch (flight.go)
		m.flightGround()
		m.groundReplaced = true
		return
	}
	if m.TopDown() { // class 13's phase 1 takes the tick's: no probe, landing, jump, crouch or air-tick count (topdown.go)
		m.topDownGround(s)
		m.groundReplaced = true
		return
	}
	// The wall climb's modifier hangs while the statescript's climb state is on (wallclimb.go).
	if m.Climbing {
		m.climbBegin(s.frame)
	} else {
		m.climbEnd()
	}
	switch { // the ledge's and the timed move's controllers share flag 0x20 and the ledge block (timedmove.go)
	case m.ledgeOn:
		m.ledgeBegin()
	case m.timedOn:
		m.timedBegin()
	default:
		m.ledgeEnd()
	}
	var under bool
	// a tick whose climb found a wall probes no ground
	m.metFound = false
	if !(m.flags&climbFlag != 0 && m.climbSearch(s.frame, s.dt, s.right, s.forward, s.axes)) { // a wall found: no ground of the step's own
		s.ground, s.hasGround, under = m.probe(s.dt)
		m.stepGround, m.stepGroundOK, m.stepProbed = s.ground, s.hasGround, true
		if m.parent != 0 && !(s.hasGround && s.ground.Owner == m.parent && uint32(s.ground.Part) == m.parentSub) {
			// CODE: the carry record is zero when the probe's ground is not the parent (the move sweeps no carry), and the
			// spring, with a ground record (+0x60, +0x64) other than the state's parent (+0x10A0, +0x10A4), measures the body
			// over the place as the parent's frame holds it where it measures the
			// ground's height in the parent's frame otherwise: its start is the body less the carry, not plus. MEASURED
			// (s64 step oracle, Lijiang spawn door leaf 800008DD:137, run 20261108-023757 frames 4431, 4447, 4467: a correction put the
			// body at the leaf's posed place, 0.20 m under its bind one): the client rose by the spring to the bind place's height
			// with no move across (place within 3 mm, spring offset within 2 mm); with the carry swept it went 0.46 m along.
			s.start[0] = f32(m.Position[1] - m.carryShift[1])
			m.carryShift = [3]float64{}
		}
		m.relinkVelocity(s.dt, s.ground, s.hasGround)
	}
	m.transitions(s.ground, s.hasGround, under, s.jump, s.crouch, active)
	if wasCrouched && !m.Crouched() {
		m.crouchEnd, m.hasCrouchEnd = s.frame, true
	}
}

// velocityPhase is the climb's velocity or the ground friction, acceleration, speed cap and gravity (the spring and the
// thrusts ran before it: tick). It returns whether the body is on the ground after it and the normal the move starts from.
func (m *Mover) velocityPhase(s *tickState) (bool, [3]float64) {
	grounded := m.flags&m.r.inAir == 0
	normal := [3]float64{0, 1, 0}
	if grounded && s.hasGround {
		normal = s.ground.Normal
	}
	vx, vy, vz := m.Velocity[0], m.Velocity[1], m.Velocity[2]
	horizontal := [3]float64{vx, 0, vz}
	dt := s.dt
	if f := m.flightLive(); f != nil { // the free flight's velocity phase takes the tick's; it carries the body (no gravity)
		m.flightVelocity(s, f.rate)
		return false, normal
	}
	// The ledge goes first, and a grab leaves the wall's stage out. MEASURED (match 7032363081772344871, ring B, ticks 11376 to
	// 11386): during a ledge grab with the climb at status 4 the fell flag stays set and the air ticks go up, where the wall's
	// stage would have cleared the flag at each of them.
	climbing := m.ledgeStage(dt, s.forward, s.axes)
	m.timedStepDone()
	if !climbing {
		climbing = m.climbVelocityPhase(s.frame, dt, s.right, s.forward)
	}
	if up, roped := m.ropeFrame(); !climbing && roped { // a rope's phase runs these in a context whose up is the rope (rope.go)
		m.ropeVelocityPhase(s, grounded, up)
	} else if !climbing {
		if m.ClimbAttached() { // status 2: its spring and its least rise have changed the velocity since it was read
			grounded = m.flags&m.r.inAir == 0
			vy = m.Velocity[1]
			horizontal = [3]float64{m.Velocity[0], 0, m.Velocity[2]}
		}
		m.friction(dt, horizontal, vy, grounded)
		if m.ClimbAttached() {
			m.attachedAccelerate(dt, s.right, s.forward, s.axes)
		} else {
			m.accelerateUp(dt, s.right, s.forward, s.axes, grounded, m.groundRopeUp(grounded, normal))
		}
		m.capSpeed(horizontal, s.axes)
	}
	grounded = m.flags&m.r.inAir == 0
	switch {
	case climbing:
		// the climb or the ledge made the velocity: no gravity
	case m.carried():
		// an ability carries the body: no gravity
	case !grounded:
		vx, vy, vz = m.Velocity[0], m.Velocity[1], m.Velocity[2]
		gravity := m.values.GravityScale
		step := f32(f32(-m.r.gravity*gravity) * f32(dt)) // the one float32 step adds to both
		m.Velocity = [3]float64{vx, f32(vy + step), vz}
		m.fall = f32(m.fall + step)
	case m.groundGravityOn():
		m.groundGravity(dt, s.right, s.forward, s.axes, normal) // the grounded branch (groundgravity.go)
	}
	return grounded, normal
}

// fallAfter is the state's +832 after the move: gravity's part of the velocity, added
// up in the air, 0 at the landing (where the client hands it to the body: vt+0x88) and while going
// up, never more than the fall speed. In the air the client keeps the fall's direction n = f * r and its length
// r * l2, r being rsqrtps(l2) refined once, r' = (3 - (r*r)*l2) * (r*0.5), and when the
// move's projection p = n.v is below that length it stores n * p: so the stored fall is
// n*(n*v), not v, which differs from v in the last bits.
func (m *Mover) fallAfter(vertical float64) {
	fall := m.fall
	if math.Abs(fall) <= tinyF {
		return
	}
	if m.landed {
		m.fall = 0
	} else if m.flags&m.r.inAir != 0 {
		if f32(-m.r.gravity*m.values.GravityScale)*vertical < 0 {
			m.fall = 0 // going up
		} else {
			m.fall = clientFallStore(float32(fall), float32(vertical))
		}
	}
}

// fallFloor is the squared length under which the client takes length -1 instead of normalising.
const fallFloor = float32(1.17549435e-36)

// clientFallStore is the fall's up part the client stores for the fall f (x and z 0) after a move whose up part is v
// : unchanged when n*v is not below the length, else n*(n*v), each product rounded to float32.
func clientFallStore(f, v float32) float64 {
	l2 := float32(f * f) // (x*x + y*y) + z*z with x = z = 0
	n, length := f, float32(-1)
	if l2 >= fallFloor {
		r := contacts.RsqrtEstimate(l2)
		rp := float32(3-float32(float32(r*r)*l2)) * float32(r*0.5)
		n, length = float32(f*rp), float32(rp*l2)
	}
	p := float32(n * v) // (n.y*v.y + n.x*v.x) + n.z*v.z, the zero lanes add nothing
	if !(p < length) {
		return float64(f)
	}
	return float64(float32(n * p))
}

func (m *Mover) transitions(ground collision.Ground, hasGround, under, jump, crouch bool, active []*Mod) {
	flags := m.flags
	if flags&m.r.inAir != 0 {
		vx, vy, vz := m.Velocity[0], m.Velocity[1], m.Velocity[2]
		var n [3]float64
		if hasGround {
			n = ground.Normal
		}
		limit := m.r.landLimit
		if len(active) > 0 {
			limit = intent(active, landLimitMod, m.r.landLimit)
		}
		// A raised limit (the Seismic Slam's 99999) lands the body on any ground the probe finds, also while it still rises, as
		// the client does. MEASURED: on the Practice Range's 32 degree slope (ds1 run 20261126-175141, frames 2106, 2763, 3446,
		// 4142) and on a Dorado kerb 0.37 m over the feet (dz9 run 20261126-165703, frames 5619-5624) the client stood on the
		// ground the tick after the take-off, where a server that kept a rising body in the air flew on, up to 0.39 m apart.
		if hasGround && vx*n[0]+vy*n[1]+vz*n[2] < limit {
			if flags&(jumpedFlag|fellFlag) != 0 {
				flags &^= jumpedFlag | fellFlag
				m.AirTicks = 0
				m.landed = true
			}
		} else {
			m.AirTicks++
		}
	} else if !hasGround {
		m.AirTicks = 0
		flags = flags&^jumpedFlag | fellFlag
	}
	flags &^= notGroundUnder
	m.keepNotGround = m.keepNotGround && flags&m.r.inAir != 0
	if under {
		flags |= notGroundUnder
	}
	if jump {
		if flags&(m.r.inAir|jumpLatch) == 0 {
			m.Velocity[1] = m.values.JumpSpeed // on the ground
			m.AirTicks = 0
			flags = flags&^(fellFlag|realJump) | jumpedFlag | realJump | jumpLatch
		}
	} else if flags&m.r.inAir == 0 {
		flags &^= jumpLatch
	}
	m.flags = flags
	want := 0.0
	if crouch && flags&m.r.inAir == 0 {
		want = 1.0
	}
	if len(active) > 0 {
		want = intent(active, CrouchIntent, want)
	}
	m.stance(want > 0.5)
}

// stance crouches or stands up if the new capsule fits where the capsule is now (the engine's
// fit test, then the body takes the new shape). The capsule does not move: the spring offset takes
// the difference of the pogo heights, and the second offset starts from there.
func (m *Mover) stance(crouch bool) {
	if crouch == m.Crouched() {
		return
	}
	d := m.base
	body := m.engineBody()
	radius, segment := m.capsule(crouch)
	top := f32(segment + radius)
	if !body.Fits(float32(radius), float32(top)) {
		return
	}
	body.SetCapsule(float32(radius), float32(top))
	m.flags &^= crouchedFlag
	if crouch {
		m.flags |= crouchedFlag
	}
	difference := f32(d.CrouchPogo - d.StandPogo)
	if difference < 0 {
		if crouch {
			m.spring = math.Max(-d.CrouchPogo, f32(m.spring-difference))
		} else {
			m.spring = math.Max(-d.StandPogo, f32(difference+m.spring))
		}
		m.spring2 = m.spring
	}
}
