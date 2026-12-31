// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"maps"
	"slices"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
)

// Checkpoint is the mover as it was before a tick, for running that tick again (Restore). Taken only when the mover holds no
// mechanism whose state lives behind a pointer and is not copied (an ability, a pending dash or rewind, a roll): Checkpoint
// reports false then. The modifier lists of the MoveTo pull and the rope are copied: an ended entry stays listed until the
// owner's reconcile prunes it, which needs a state of the body sent to the
// owner, so outside a correction one stays for the rest of the life (s170: Doomfist's Seismic Slam at 3487..3526 blocked every
// later checkpoint of the s168 run), and the client steps its prediction again with the list as it stands (the entries carry
// their ticks, the client's list is not rolled back).
type Checkpoint struct{ m Mover }

// Checkpoint copies the mover's state (its lists and maps cloned, the mods and velocity operations by value).
func (m *Mover) Checkpoint() (*Checkpoint, bool) {
	c, ok := m.checkpoint(nil)
	if ok {
		c.m.history = slices.Clone(m.history)
	}
	return c, ok
}

// checkpoint is Checkpoint with the history not cloned: the caller keeps every write off the mover's history until Restore. into,
// when not nil, is filled and given back instead of a new one.
func (m *Mover) checkpoint(into *Checkpoint) (*Checkpoint, bool) {
	if len(m.abilities) > 0 || len(m.kit.rewinds) > 0 || len(m.kit.dashes) > 0 || m.roll != nil {
		return nil, false
	}
	c := into
	if c == nil {
		c = new(Checkpoint)
	}
	*c = Checkpoint{m: *m}
	c.m.mods, c.m.components = cloneMods(m.mods), cloneMods(m.components)
	c.m.statePushes = make(map[[4]int]*VelocityEntry, len(m.statePushes))
	for k, e := range m.statePushes {
		v := *e
		c.m.statePushes[k] = &v
	}
	c.m.pushSeen = maps.Clone(m.pushSeen)
	c.m.thrusts = make(map[[3]int]*Thrust, len(m.thrusts))
	for k, t := range m.thrusts {
		v := *t
		c.m.thrusts[k] = &v
	}
	c.m.pushes, c.m.knocks = slices.Clone(m.pushes), slices.Clone(m.knocks)
	c.m.pull, c.m.ropes = m.pull.clone(), m.ropes.clone()
	return c, true
}

// FallFramesLeft is how many ticks on a body in the air that nothing holds lands: the tick whose step sets it on the ground, as
// the owner's client steps it itself (driver deltaBuild.landing: the owner frames before it go as acks). It steps the mover
// from a checkpoint and puts it back, once on the last command's keys and once with them let go, and takes the sooner landing:
// the commands to come are the client's (the server steps each at its frame's tick or as it comes, OW174_COMMAND_LEAD), and the window must open no later
// than the frame before the landing, while opening a tick early only sends one more ack. The look-ahead runs again at every
// frame from where the body is, so only the last tick's keys are guessed. False when the body stands, a pull, ledge, wall or
// timed move holds it, the mover takes no checkpoint, or it lands no sooner than most ticks on.
func (m *Mover) FallFramesLeft(most int) (int, bool) { return m.fallFramesLeft(most, 0, true) }

// FallFramesIn is FallFramesLeft for a caller to whom every landing at sure or sooner is one answer and every later one (to most)
// another: the landing it gives is in the same of the two as the soonest, though it may be a later one. So a peek stops looking
// for a sooner landing once none can change which (driver deltaBuild.landing's window), and it takes fewer steps.
func (m *Mover) FallFramesIn(most, sure int) (int, bool) { return m.fallFramesLeft(most, sure, false) }

func (m *Mover) fallFramesLeft(most, sure int, exact bool) (int, bool) {
	if !m.Falling() || !m.hasLast || m.quantaUS == 0 {
		return 0, false
	}
	keys := m.last
	free := commands.Command{Frame: keys.Frame, Yaw: keys.Yaw, Pitch: keys.Pitch, Subframe: commands.NoSubframe}
	// A step reads of its command only the throttles, the jump and crouch buttons, the view, the frames and, on a carrier's
	// ground, the step delay (readCommand, aim, carrierLead): with no throttle, jump or crouch, and no step delay read, the keys
	// let go step as the keys do, and their peek would only find the same landing again.
	idle := keys.Forward == 0 && keys.Right == 0 && keys.Buttons&(commands.Jump|commands.Crouch) == 0
	left, found := 0, false
	for _, command := range [2]commands.Command{keys, free} {
		limit := most
		if found {
			limit = left - 1 // only a sooner landing changes the answer, and a peek stops at its first landing
			if !exact && left <= sure {
				limit = 0 // a sooner landing is the same answer
			} else if !exact {
				limit = sure // only a landing at sure or sooner changes the answer
			}
		}
		if limit < 1 {
			break
		}
		n, ok, delayRead := m.fallPeek(command, limit)
		if ok && (!found || n < left) {
			left, found = n, true
		}
		if idle && !delayRead {
			break
		}
	}
	return left, found
}

// Falling says the body is in the air and no pull, ledge, wall or timed move holds it.
func (m *Mover) Falling() bool {
	return m.Airborne() && m.flags&pulledFlag == 0 && !m.ledgeOn && !m.Climbing && !m.timedOn
}

// fallPeek steps the mover on command's keys from a checkpoint until it lands, at most most ticks, and puts it back; delayRead
// says a step read the command's step delay.
func (m *Mover) fallPeek(command commands.Command, most int) (left int, landed, delayRead bool) {
	if need := len(m.history) + most; cap(m.peekHistory) < need {
		m.peekHistory = make([]Snapshot, 0, need) // before the checkpoint, which the restore puts back
	}
	room := m.peekRoom
	m.peekRoom = nil // a peek begun while this one runs fills a checkpoint of its own
	c, ok := m.checkpoint(room)
	if !ok {
		m.peekRoom = room
		return 0, false, false
	}
	// the steps write a copy of the history, in room the mover keeps: the restore puts the history back untouched, with no clone
	m.history, m.historyRoom = append(m.peekHistory[:0], m.history...), nil
	// The physics side goes back too, which Restore keeps: the body's contacts, caches and rounds, and the map's objects asked for
	// where the body was. Kept from the look-ahead, the next real step met the objects round the landing it guessed, with the
	// place and reach of the ask before it, and began from the contacts and rounds of a step the client never stepped.
	body := m.body
	var kept contacts.Kept
	if body != nil {
		kept = body.Keep()
	}
	defer func() {
		m.restoreOnce(c)
		m.body, m.near, m.both = body, c.m.near, c.m.both
		m.peekRoom = c // the checkpoint is not read again: the next peek fills it anew
		if body != nil {
			body.Put(kept)
		}
	}()
	dt := float64(m.quantaUS) * 1e-6
	m.delayRead = false // the restore puts the checkpoint's back
	// no script runs while it steps: one answer for every step
	m.peek = peekSteps{pure: m.pureWorld != nil && m.pureWorld()}
	for n := 1; n <= most; n++ {
		command.Follows, command.Frame = command.Frame, command.Frame+1
		m.Step(command, dt, 0)
		if !m.Airborne() {
			return n, true, m.delayRead
		}
	}
	return 0, false, m.delayRead
}

// peekSteps is what a fall's look-ahead knows of its steps in a world whose rays only answer (Mover.pureWorld): no script runs and no
// object moves between them, so a step asks again only what its own place changes.
type peekSteps struct {
	pure bool // the steps are such a look-ahead's
	// met says an earlier step gave the engine's body what stops it, as collides and priority chose it (bodiesToMeet).
	met      bool
	collides bool
	priority int16
}

// peekMeets reports whether the engine's body already has what this step of a look-ahead would give it: the objects asked for
// hold every one the step can touch (meet, whose room a move takes off itself), and the characters are chosen as they were. Else
// it notes that the step gives them. A character with no entity would lose its contact and get a new one (contacts.SetObstacles).
func (m *Mover) peekMeets() bool {
	if !m.peek.pure {
		return false
	}
	p := peekSteps{pure: true, met: true, collides: m.values.CharacterCollision != 0, priority: m.Priority()}
	if m.peek != p {
		m.peek = p
		return false
	}
	return !m.pastNear(0) && !slices.ContainsFunc(m.obstacles, func(o contacts.Obstacle) bool { return o.Shape == nil && o.Entity == 0 })
}

// clone is the pull's list with its entries and the wanted configuration copied.
func (s pullSlot) clone() pullSlot {
	out := s
	out.entries = make([]*pullEntry, len(s.entries))
	for i, e := range s.entries {
		v := *e
		out.entries[i] = &v
	}
	if s.want != nil {
		w := *s.want
		out.want = &w
	}
	return out
}

// clone is the rope's list with its entries, the hung rope and the wanted configuration copied.
func (s ropeSlot) clone() ropeSlot {
	out := s
	out.entries = make([]*ropeEntry, len(s.entries))
	for i, e := range s.entries {
		v := *e
		out.entries[i] = &v
	}
	if s.hung != nil {
		h := *s.hung
		out.hung = &h
	}
	if s.want != nil {
		w := *s.want
		out.want = &w
	}
	return out
}

func cloneMods(in map[ModKey]*Mod) map[ModKey]*Mod {
	out := make(map[ModKey]*Mod, len(in))
	for k, mod := range in {
		v := *mod
		out[k] = &v
	}
	return out
}

// Restore puts the mover back to the checkpoint (the physics body teleported to its place, as Relocate does), keeping what the
// statescript set on it since (the next frame's input push, the eye offset) and the physics side (the body, the obstacles, the
// objects).
func (m *Mover) Restore(c *Checkpoint) {
	body, obstacles, near, both, objects := m.body, m.obstacles, m.near, m.both, m.objects
	push, hasPush, eye := m.inputPush, m.hasInputPush, m.eyeOffset
	*m = c.m
	m.inputPush, m.hasInputPush, m.eyeOffset = push, hasPush, eye
	m.mods, m.components = cloneMods(c.m.mods), cloneMods(c.m.components)
	m.statePushes = make(map[[4]int]*VelocityEntry, len(c.m.statePushes))
	for k, e := range c.m.statePushes {
		v := *e
		m.statePushes[k] = &v
	}
	m.pull, m.ropes = c.m.pull.clone(), c.m.ropes.clone()
	m.body, m.obstacles, m.near, m.both, m.objects = body, obstacles, near, both, objects
	if m.body != nil {
		m.body.Teleport(contacts.V3{float32(m.Position[0]), float32(f32(m.Position[1] + m.lift())), float32(m.Position[2])})
	}
}

// restoreOnce is Restore of a checkpoint that is not used again (fallPeek's): its own lists and maps go back to the mover, not
// clones of them.
func (m *Mover) restoreOnce(c *Checkpoint) {
	body, obstacles, near, both, objects := m.body, m.obstacles, m.near, m.both, m.objects
	push, hasPush, eye := m.inputPush, m.hasInputPush, m.eyeOffset
	*m = c.m
	m.inputPush, m.hasInputPush, m.eyeOffset = push, hasPush, eye
	m.body, m.obstacles, m.near, m.both, m.objects = body, obstacles, near, both, objects
	if m.body != nil {
		m.body.Teleport(contacts.V3{float32(m.Position[0]), float32(f32(m.Position[1] + m.lift())), float32(m.Position[2])})
	}
}

// EndServerOnlyBefore ends the server-only mods and velocity operations still on (ModSpec.ServerOnly, VelocityEntry.ServerOnly)
// so that they do not act in frame, and reports whether one would have acted there. The owner's client never has them: in the
// frame its hold of the body ends (the pin's end in the statescript of that frame) it steps the body itself without them, so
// the server's tick of that frame must leave them out too (match.Player.TakeCommands, restepAtHoldEnd).
func (m *Mover) EndServerOnlyBefore(frame int) bool {
	acted := false
	for _, list := range [2]map[ModKey]*Mod{m.mods, m.components} {
		for _, mod := range list {
			if mod.ServerOnly && mod.acts(frame) {
				acted = true
				mod.End, mod.HasEnd = frame, true
			}
		}
	}
	for _, e := range m.statePushes {
		if e.ServerOnly && e.acts(frame) {
			acted = true
			e.End = frame
		}
	}
	return acted
}

// ServerOnlyActs reports whether a server-only mod or velocity operation of the checkpoint acts in frame.
func (c *Checkpoint) ServerOnlyActs(frame int) bool {
	for _, list := range [2]map[ModKey]*Mod{c.m.mods, c.m.components} {
		for _, mod := range list {
			if mod.ServerOnly && mod.acts(frame) {
				return true
			}
		}
	}
	for _, e := range c.m.statePushes {
		if e.ServerOnly && e.acts(frame) {
			return true
		}
	}
	return false
}
