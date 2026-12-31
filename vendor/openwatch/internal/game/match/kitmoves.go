// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"sort"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// A body's statescript moves its mover (package mover): a turn state steers the yaw, the view locks hold the yaw and the
// pitch within their limits, the client's controller keeps the turn's rate in the turn state's variable, and the graphs'
// dashes and rewinds are walked. Each acts from the mover's next tick, as the movement mods do.

const (
	turnClass = "STUStatescriptStateSteer"
	lockClass = "STUStatescriptStateLimitAim"
	// lockFar is the bound of a view lock that names none (9999999 degrees, in float32 radians).
	lockFar = 174532.90625
)

// kitView is what the view's controllers keep from their states' begins: a turn state's rates, which the client reads at
// its begin, and a view lock's values where its m_behavior says to read them there.
type kitView struct {
	turns map[*runtime.State]keptTurn
	locks map[*runtime.State]keptLock
}

type keptTurn struct {
	counter int
	steer   mover.Steer
}

type keptLock struct {
	counter int
	lock    lockValues
	parent  uint32  // the parent the lock last saw (+0x1E8; none at its read)
	angle   float64 // that parent's angle then (+0x204; 0 at its read)
}

// lockValues are a view lock's values in radians: its yaw and pitch, and the bounds about them.
type lockValues struct{ yaw, pitch, yawLow, yawHigh, pitchLow, pitchHigh float64 }

// controllerOf is the entity that controls a player's body for its statescript: the player's own, none for a hero bot.
func controllerOf(p *Player) uint32 {
	if p.bot != nil {
		return 0
	}
	return p.entity
}

// scriptBody is the entity a body statescript runs on, which the hooks of its kit act on. The client runs a graph on its own
// entity: the movement action (0xd2b350) hangs its operations on its entity's mover, a dash and a rewind walk its entity's
// controller, a concealment sets its entity's word. So a body pet's script (Echo's copy, D.Va's mech, B.O.B.) acts on the pet,
// never on the master, whose client runs it and whose reach (filter facts, view, On Fire) it is wired with (s84, s85).
type scriptBody struct {
	p   *Player          // the master: the player whose own body it is, or whose pet
	pet *entities.Entity // the body pet; nil for the player's own hero body
}

// mover is the body's mover: the pet's own, else the player's body's (parked while the controls drive a pet).
func (b scriptBody) mover() *mover.Mover {
	if b.pet != nil {
		return b.pet.Mover()
	}
	return b.p.mover
}

// wireKitMoves gives a body statescript the mover that walks its dashes and rewinds and takes its movement actions, its
// concealment (the player's own body only: a pet's word is the made set's, entities.Entity.ConcealBits) and combat's restore of a
// rewind's health, each on the body the script runs on (scriptBody).
func (m *Match) wireKitMoves(b scriptBody, script *driver.BodyScript) {
	if script == nil {
		return
	}
	p := b.p
	script.World.Concealed = nil
	if b.pet == nil {
		script.World.Concealed = func(team int, key *runtime.State, on bool) bool { return m.conceal(p, team, key, on) }
	}
	script.World.ServerMoves = true // a TeleportTo or the end of an Attach moves the body: the client's graphs do not
	script.World.Pushes = func(entries []mover.VelocityEntry) { m.pushOn(b, entries) }
	script.World.Moves = nil
	if !m.deps.Settings.NoRewindDash {
		script.World.Moves = func(k driver.KitMove) {
			mv := b.mover()
			if mv == nil {
				return
			}
			if k.Dash != nil {
				mv.Dash(mover.Blink(*k.Dash))
			} else {
				mv.Rewind(k.To, k.Hold)
			}
		}
	}
	script.World.Restore = func(entity uint32, to [3]float64) bool { return m.combat.RestorePools(entity, to) > 0 }
}

// pushOn takes a movement action's entries for the mover of the body that ran it. The steered mover's (the player's body, or
// the pet the controls drive) wait for the command's hangPushes while a command runs, as before. Any other body's (an undriven
// pet stepped by the set, the parked body beside the pet it drives) hang on its own mover from its next frame; before that
// mover's first frame they are dropped.
func (m *Match) pushOn(b scriptBody, entries []mover.VelocityEntry) {
	p, mv := b.p, b.mover()
	if mv == nil {
		return
	}
	if steered, _ := p.steered(); steered == mv {
		p.pushes = append(p.pushes, entries...)
		if !p.inCommand {
			m.hangLaunchedPushes(p)
		}
		return
	}
	if frame, ok := mv.LastFrame(); ok {
		m.hangOn(p, mv, entries, frame)
	}
}

// hangPushes hangs the velocity entries the script made in command frame on the mover that is steered. Such an entry acts
// in the following frame and in no other (client 0xc32860: it begins one past the clock and ends one later). One that would
// begin at or before the mover's last frame is dropped, with a line in the log at every power of two.
func (m *Match) hangPushes(p *Player, frame int) {
	entries := p.pushes
	p.pushes = nil
	mv, _ := p.steered()
	m.hangOn(p, mv, entries, frame)
}

// hangOn is hangPushes's hang of the entries on one mover after command frame frame.
func (m *Match) hangOn(p *Player, mv *mover.Mover, entries []mover.VelocityEntry, frame int) {
	for _, e := range entries {
		e.Start, e.End, e.ID[2] = frame+1, frame+2, frame+1
		if mv.HangVelocity(e) {
			continue
		}
		if n := m.late.Hit(p.name); n > 0 {
			m.logf("%s: a movement action of frame %d came too late for the mover and is dropped (%d so far)", p.name, frame, n)
		}
	}
}

// hangLaunchedPushes hangs the velocity entries the body's script hung outside its own command run: an instance another
// entity launched on it begins at the launch (runtime.Component.Launch, the client's create+start 0xA0F200 -> 0x1B94E90), so its
// movement action's entries act on the mover's next frame alone, as a knock given at the same moment does (Mover.beginKnock;
// the client's action and knock both start at the mover's clock + 1, 0xC32860 and 0xC326E2). A mover that has run no frame yet
// keeps them for the next command's hangPushes.
func (m *Match) hangLaunchedPushes(p *Player) {
	mv, _ := p.steered()
	if mv == nil {
		return
	}
	frame, ok := mv.LastFrame()
	if !ok {
		return
	}
	m.hangPushes(p, frame)
}

// facing is the body's yaw and pitch for its statescript's questions about its own facing; nil with the view's
// controllers off, when it is the command's aim.
func (m *Match) facing(mv *mover.Mover) *[2]int {
	if m.deps.Settings.NoSteering {
		return nil
	}
	return &[2]int{mv.Yaw, mv.Pitch}
}

// keepSteerRate writes the rate the mover steered this tick into the turn state's variable (m_out_currentRate), as the client's
// controller does, before the statescript runs the command.
func (m *Match) keepSteerRate(mv *mover.Mover, script *driver.BodyScript) {
	if script == nil || m.deps.Settings.NoSteering || mv.Flags()&mover.Steering == 0 {
		return
	}
	state := firstOn(script.Comp, turnClass)
	if state == nil {
		return
	}
	target, ok := expr.Lvalue(state.Node.Fields["m_out_currentRate"])
	if !ok {
		return
	}
	rate := expr.F32(mv.SteerRate())
	if was, isFloat := state.Inst.FindVar(target.Scope, target.ID, true).Value().(float64); isFloat && was == rate {
		return
	}
	state.Inst.Write(target, true, rate)
}

// trackView hands the mover the turn state and the view locks the statescript has on after it ran command frame frame.
func (m *Match) trackView(p *Player, mv *mover.Mover, script *driver.BodyScript, frame int) {
	var steer *mover.Steer
	var lock *mover.ViewLock
	if script != nil && !m.deps.Settings.NoSteering {
		steer = p.kitView.turn(script.Comp)
		parent := mv.Parent()
		lock = p.kitView.lock(script.Comp, mv.PitchLimit(), parent, m.parentAngle(parent))
	}
	if script != nil {
		steer, lock = script.HoldEndView(steer, lock) // a view an unpredicted end changed waits for its apply
	}
	mv.TrackSteer(steer, frame)
	mv.TrackViewLock(lock, frame)
}

// firstOn is the first state of a class that is on and that the client runs; nil for none. The component's list of the class's
// states (StatesOf) is in the order of a walk of its instances and their states, and is made again only when one is made or goes.
func firstOn(c *runtime.Component, class string) *runtime.State {
	for _, state := range c.StatesOf(class) {
		if state.Active && !state.Node.ServerOnly {
			return state
		}
	}
	return nil
}

// turn is the turn state on, its rates (m_accel the acceleration, m_decel the decay, m_maxRate the cap, in
// degrees) as they were at its begin; nil when none is on.
func (k *kitView) turn(c *runtime.Component) *mover.Steer {
	state := firstOn(c, turnClass)
	if state == nil {
		return nil
	}
	if kept, ok := k.turns[state]; ok && kept.counter == state.Counter {
		return &kept.steer
	}
	f, inst := state.Node.Fields, state.Inst
	steer := mover.Steer{Accel: number(inst, f["m_accel"], 0), Decay: number(inst, f["m_decel"], 0), Cap: number(inst, f["m_maxRate"], 0),
		Key: [3]int{inst.ID, state.Index, state.Counter}}
	if k.turns == nil {
		k.turns = map[*runtime.State]keptTurn{}
	}
	clear(k.turns)
	k.turns[state] = keptTurn{state.Counter, steer}
	return &steer
}

// lock is the view's limits of the view locks on, as the client sets them: each lock's bounds are
// intersected, about the yaw and pitch of the one begun last; the pitch's within the mover's pitch limit (+-89 degrees). nil when none is on.
//
// A lock's yaw is kept in its body's parent's turn (0xCAC810, READ): reading its values (at its begin, or at every call when
// m_behavior is 0) clears the parent it saw (+0x1E8 = none, 0xCACBEF) and that parent's angle (+0x204 = 0, 0xCACE6D). At each
// call, when the body's parent is not the one kept, the yaw +0x1EC takes kept angle less the new one added (0xCACE82..0xCACEA2:
// (kept - angle) + yaw in float32); the parent and angle are kept (0xCACEBD, 0xCACECB) and the lock's yaw is the angle plus
// +0x1EC (0xCACEE6). So while the body rides a turning carrier the lock turns with it from the carrier's angle at the lock's
// begin or the boarding. angle is parentAngle of parent (0 with none).
func (k *kitView) lock(c *runtime.Component, pitchLimit float64, parent uint32, angle float64) *mover.ViewLock {
	var on []*runtime.State
	for _, state := range c.StatesOf(lockClass) {
		if state.Active && !state.Node.ServerOnly {
			on = append(on, state)
		}
	}
	if len(on) == 0 {
		clear(k.locks)
		return nil
	}
	sort.Slice(on, func(i, j int) bool { return on[i].Begun < on[j].Begun })
	if k.locks == nil {
		k.locks = map[*runtime.State]keptLock{}
	}
	kept := map[*runtime.State]keptLock{}
	yawLow, yawHigh, pitchLow, pitchHigh := -lockFar, lockFar, -lockFar, lockFar
	var last lockValues
	for _, state := range on {
		values := lockOf(state)
		var keptParent uint32
		var keptAngle float64
		if data.Truthy(state.Node.Fields["m_behavior"]) { // read at its begin only
			if was, ok := k.locks[state]; ok && was.counter == state.Counter {
				values, keptParent, keptAngle = was.lock, was.parent, was.angle
			}
		}
		if parent != keptParent {
			values.yaw = expr.F32(expr.F32(keptAngle-angle) + values.yaw)
		}
		kept[state] = keptLock{state.Counter, values, parent, angle}
		yawLow, pitchLow = math.Max(yawLow, values.yawLow), math.Max(pitchLow, values.pitchLow)
		yawHigh, pitchHigh = math.Min(yawHigh, values.yawHigh), math.Min(pitchHigh, values.pitchHigh)
		last = values
		last.yaw = expr.F32(angle + values.yaw)
	}
	k.locks = kept
	return &mover.ViewLock{
		Yaw: last.yaw, YawLow: expr.F32(yawLow + last.yaw), YawHigh: expr.F32(yawHigh + last.yaw),
		PitchLow:  math.Max(math.Min(expr.F32(pitchLow+last.pitch), pitchLimit), -pitchLimit),
		PitchHigh: math.Max(math.Min(expr.F32(pitchHigh+last.pitch), pitchLimit), -pitchLimit),
	}
}

// lockOf is a view lock's values now: its yaw m_baseYawInDegrees and pitch m_basePitchInDegrees (none 0), their bounds m_minYawOffsetInDegrees and
// m_maxYawOffsetInDegrees, m_minPitchOffsetInDegrees and m_maxPitchOffsetInDegrees (none 9999999 degrees either way), all in degrees made radians.
func lockOf(state *runtime.State) lockValues {
	f, inst := state.Node.Fields, state.Inst
	radians := func(field string, none float64) float64 {
		return expr.F32(number(inst, f[field], none) * float64(float32(0.017453292)))
	}
	return lockValues{
		yaw: radians("m_baseYawInDegrees", 0), pitch: radians("m_basePitchInDegrees", 0),
		yawLow: radians("m_minYawOffsetInDegrees", -9999999), yawHigh: radians("m_maxYawOffsetInDegrees", 9999999),
		pitchLow: radians("m_minPitchOffsetInDegrees", -9999999), pitchHigh: radians("m_maxPitchOffsetInDegrees", 9999999),
	}
}

// parentAngle is the angle a view lock keeps its yaw against (0xD1EEF0 takes the body's parent): the yaw of the parent's
// forward, atan2f of x and z of the third row of its matrix (0x68BFC0), 0 with no parent or one the match does not carry.
// shortcut: the parent's pose is the server's now (carrierPose), not its record sampled at the step's time; a carrier that
// turns under a lock sits up to a view delay of turn off.
func (m *Match) parentAngle(parent uint32) float64 {
	if parent == 0 {
		return 0
	}
	if _, q, ok := m.carrierPose(parent, 0, false); ok {
		return forwardYaw(q)
	}
	return 0
}

// forwardYaw is atan2f of x and z of the third row of a turn's matrix, the rows 0x68BFC6 builds lane by lane from the
// quaternion (x, y, z, w).
func forwardYaw(q props.Quat) float64 {
	x, y, z, w := q[0], q[1], q[2], q[3]
	tx, ty, tz := x+x, y+y, z+z
	row2x := float32(x*tz) + float32(w*ty)
	row2z := float32(-float32(x*tx)-float32(y*ty)) + 1
	return float64(float32(math.Atan2(float64(row2x), float64(row2z))))
}
