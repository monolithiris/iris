// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/eventlog"
	"slices"

	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

// heldBodies are what the possession states of the graphs have given a player. control, slot 0 of component 44, is the body
// a control state gave. No made entity but a body pet can be driven; the value of another is kept for the graphs to read,
// and the client is never told of it. view, slot 1, is the body a view state looks through. 0 in either is the own body.
// Slot 2, the
// primary possessable, is the player's own body unless a control state with m_becomePrimary (nodes.possessPrimary) names
// another (primary): Echo's Duplicate makes the copy primary, so the copy's graphs that message "the primary possessed of my
// controller" reach the copy (D.Va's Self-Destruct ejects the copy's pilot), not her parked body. H1 of the possession study
// (slot 2 never moves) is refuted by that field's data: 1 on Duplicate's two control states, 0 on the mech's and the tire's.
//
// The graphs read these at once. The owner's client is told by settlePossessions, when it can control the pet, and at a
// release.
type heldBodies struct {
	control, view, primary uint32
	viewDirty              bool // a view change the owner's client is not told yet (settlePossessions)
}

// possessionSlots are the three entities of component 44: the body controlled, the body looked through and the primary
// possessable. A control no state holds is the primary's, which is the player's own body but for a control state that made another
// one it. A view no state holds is the player's own body: at Duplicate's end the camera goes back before the controls do.
func (p *Player) possessionSlots() [3]uint32 {
	base := p.body
	if pr := p.held.primary; pr != 0 && !p.m.plainEntity(pr) && (p.pending == nil || p.pending.ID != pr) {
		base = pr
	}
	slots := [3]uint32{base, p.body, base}
	if p.held.control != 0 && !p.m.plainEntity(p.held.control) {
		slots[0] = p.held.control
	}
	if p.held.view != 0 {
		slots[1] = p.held.view
	}
	if pet := p.pending; pet != nil { // the client may not have it yet
		for i := range 3 {
			if slots[i] == pet.ID {
				slots[i] = base
			}
		}
	}
	return slots
}

// slotsComponent is component 44 alone: a change of the control or the view sends nothing else.
func slotsComponent(slots [3]uint32) world.Component {
	return world.Component{Index: 44, Values: []any{slots[0], slots[1], slots[2]}}
}

// matchPossessions takes the calls of the possession states in the scripts' worlds.
type matchPossessions struct{ m *Match }

var _ nodes.Possession = matchPossessions{}

// Possess implements nodes.Possession: a state gives a player the control or the view of a body. The graphs name the player
// by the player's entity, or by the body, which owns a body's graph.
func (h matchPossessions) Possess(player, body uint32, control, primary bool) {
	if p := h.m.possessor(player); p != nil {
		if control {
			p.held.control = body
			if primary {
				p.held.primary = body
				if p.hasBody && body == p.body {
					p.held.primary = 0
				}
			}
			if p.hasBody && body == p.body {
				// the control state names the player's own body (Echo's Duplicate ends with CA861E44 n39, target self): the controls come
				// back from the pet they drive. s116: Echo drove the mech her copy of D.Va spawned (0x26A n20), whose release came after
				// n39 had taken slot 0, so Release saw another body there and the controls stayed on the mech.
				p.pending = nil
				if p.driving != nil {
					h.m.releaseControl(p)
				}
				return
			}
			h.m.recordPossess(p, body)
		} else if p.held.view != body {
			p.held.view = body
			if p.driving != nil && p.driving.ID == body {
				h.m.tellSlots(p)
			} else if h.m.bodyPet(body) == nil {
				p.held.viewDirty = true
			}
		}
	}
}

// Release implements nodes.Possession: the end of a state takes the body back, unless another state has given a different
// one since.
func (h matchPossessions) Release(player, body uint32, control bool) {
	p := h.m.possessor(player)
	if p == nil {
		return
	}
	slot := &p.held.view
	if control {
		slot = &p.held.control
		if p.held.primary == body {
			p.held.primary = 0 // the state that made it primary ended (Duplicate's copy is gone): the hero's body is again
			if p.held.view == body {
				p.held.view = 0 // the view an eject handed to it below, which no state holds
			}
		}
	}
	if *slot != body {
		// the controls went on from that body to a pet it made (Echo's copy of D.Va spawned its mech, 0x26A n7, and handed her
		// controls to it, n20): they leave it with the body's. s116: the Duplicate's end released the copy, slot 0 held the mech,
		// and Echo stayed in the mech after the copy was gone.
		if !control || p.driving == nil || *slot != p.driving.ID || p.driving.Maker != body {
			return
		}
		body = p.driving.ID
	}
	*slot = 0
	if !control {
		if pr := p.held.primary; pr != 0 && pr != body && h.m.bodyPet(pr) != nil {
			p.held.view = pr // as the controls below: out of the mech Echo looks through her copy of D.Va again
		}
		if p.driving != nil && p.driving.ID == body {
			h.m.tellSlots(p)
		} else if h.m.bodyPet(body) == nil {
			p.held.viewDirty = true
		}
		return
	}
	if p.pending != nil && p.pending.ID == body {
		p.pending = nil // never handed over: the client does not know of it
	}
	if o := p.handover; o != nil && o.pet != nil && o.pet.ID == body {
		p.handover = nil // told, not made: the client is told the controls stay
		h.m.tellSlots(p)
	}
	if p.driving != nil && p.driving.ID == body {
		if pr := p.held.primary; pr != 0 && pr != body && h.m.bodyPet(pr) != nil {
			// the controls go back to the primary possessable, not past it to the hero's body: Echo's copy of D.Va ejects
			// from its mech (0x26A n20 ends) into the copy, which Duplicate still holds (0x19EB n3)
			p.held.control = pr
			h.m.recordPossess(p, pr)
			return
		}
		h.m.releaseControl(p)
	} else if p.driving != nil && p.driving.Maker == body {
		// the controls had not reached the body yet: they are still on the mech Echo ejected from as her Duplicate ended
		h.m.releaseControl(p)
	}
}

// plainEntity reports whether the entity is a made one that is no body. The client makes it without a mover, so the
// controls cannot drive it (KNOWN-GAPS, the tire).
func (m *Match) plainEntity(entity uint32) bool {
	if m.made == nil {
		return false
	}
	e := m.made.Get(entity)
	return e != nil && !e.Body
}

// bodyPet is the made entity if it is a body, else nil.
func (m *Match) bodyPet(entity uint32) *entities.Entity {
	if m.made == nil {
		return nil
	}
	if e := m.made.Get(entity); e != nil && e.Body {
		return e
	}
	return nil
}

// possessor is the player an entity names, by the own entity or by the body; nil for any other.
func (m *Match) possessor(entity uint32) *Player {
	for _, p := range m.players {
		if !p.gone && (p.entity == entity || p.hasBody && p.body == entity) {
			return p
		}
	}
	return nil
}

// primaryPlayer is the player whose primary possessable a control state made the entity (possessPrimary); nil for none.
func (m *Match) primaryPlayer(entity uint32) *Player {
	for _, p := range m.players {
		if !p.gone && p.hasBody && entity != 0 && p.held.primary == entity {
			return p
		}
	}
	return nil
}

// buttonHeld reports whether a logical button is down on an entity. Whatever runs a script will do: a player by body or own
// entity, a ghost, a bot, a made entity. Without a script it is not known, and the evaluator has no value.
func (m *Match) buttonHeld(entity uint32, button int) (held, known bool) {
	script := m.scriptOf(entity)
	if script == nil {
		return false, false
	}
	return slices.Contains(script.Comp.Held, button), true
}

// controlOf is the controller of component 43 for the bodies a possession touches, the one taken and the one left: the body
// a
// player controls another body from has no controller, the body it controls has the player; a training bot's body has its AI
// controller (the brain's NoticeEntity, the entity its AI graphs run for, botai.go), so a graph that reads the bot's controller
// (STUConfigVarGetEntityController, aiFire) sees the brain, and any player's own body (a hero bot's or a human's) has its player entity: stock
// answers a body's controller through component 43 alike for every player (view entity
// +0xb0). Any other entity is not answered.
func (m *Match) controlOf(entity uint32) (uint32, bool) {
	for _, p := range m.players {
		if p.gone || !p.hasBody || p.held.control == 0 || p.held.control == p.body {
			continue
		}
		if entity == p.body {
			return 0, true
		}
		if entity == p.held.control {
			return p.entity, true
		}
	}
	for _, p := range m.players {
		// every player (a hero bot or a human) controls its own body through its player entity
		if !p.gone && p.hasBody && p.body == entity && p.entity != 0 && p.entity != entity {
			return p.entity, true
		}
	}
	for _, br := range m.brains {
		if b := br.pawn; b != nil && b.Entity == entity && b.NoticeEntity != 0 && b.NoticeEntity != entity {
			return b.NoticeEntity, true
		}
	}
	// a training bot's body has its AI controller from its creation (its definition names the controller definition in
	// m_defaultController; component 43), whether or not the server has made the controller's script yet (brainOf
	// makes it on first ask and not at all for a spawner with no graph): census cv1, 466 unanswered reads at 0xC0001000 0C17
	for _, b := range m.bots {
		if b != nil && b.Entity == entity && b.NoticeEntity != 0 && b.NoticeEntity != entity {
			return b.NoticeEntity, true
		}
	}
	if m.made != nil {
		return m.made.ControllerOf(entity)
	}
	return 0, false
}

// recordPossess notes the body pet of the player that a control state named. The hand-over waits for settlePossessions: the
// state can begin in the pilot's first frame, while his script is still being made and no client has the pet.
func (m *Match) recordPossess(p *Player, body uint32) {
	pet := m.bodyPet(body)
	if pet != nil && pet.Master == p.entity {
		p.pending, p.pendingFrame, p.pendingSince, p.ownRecords = pet, 0, m.made.Frame(), p.ownRecords[:0]
		if p.bodyScript != nil {
			p.pendingFrame = p.bodyScript.Comp.Frame
		}
		return
	}
	master := uint32(0)
	if pet != nil {
		master = pet.Master
	}
	m.logf("%s's control state names %08X: no body pet of theirs (body pet %v, master %08X); not handed over", p.name, body, pet != nil, master)
}

// settlePossessions hands over the named pets whose player's client is ready for it: it has had the pet's create for a
// frame, and it has confirmed the full remote frame of the pet. Recordings have this order, the pet's create, the pilot's
// variable 38, then 44, so the call comes when the tick's frames are queued. A hero bot has no client to wait for.
func (m *Match) settlePossessions() {
	for _, p := range m.players {
		if p.held.viewDirty && viewTellable(p) {
			m.tellSlots(p)
		}
		pet := p.pending
		if pet == nil {
			continue
		}
		if p.gone || pet.Gone() || p.held.control != pet.ID { // the state is over, or another one took the control
			p.pending = nil
			continue
		}
		if p.out != nil && !m.petThere(p, pet) {
			if m.made.Frame()-pet.Made == 120 {
				m.warnf("%s's pet %08X is still not on their client 120 frames after its make (create seen %v): the controls wait", p.name, pet.ID, p.seen.seen[pet.ID])
			}
			continue
		}
		if p.out != nil && !p.possessorApplied() {
			if waited := m.made.Frame() - p.pendingSince; waited < possessorWait {
				continue
			}
			m.warnf("%s's client has not stepped their body past what the server last told it %d frames after a control state named pet %08X: the controls go over",
				p.name, possessorWait, pet.ID)
		}
		if p.handover != nil {
			continue // the client has not taken the last change yet
		}
		p.pending = nil
		if m.handoverAtApply(p) && pet.Body && !pet.Gone() && pet.Mover() != nil {
			h := &handover{pet: pet, sent: m.tick, slotsAck: &slotsAck{}}
			p.handover = h
			m.sendSlots(p, h)
			continue
		}
		if p.takeControl(pet) && p.out != nil {
			m.logf("%s takes the controls of pet %08X (definition %X)", p.name, pet.ID, pet.Definition)
			m.ownPet(p, pet)
			m.tellSlots(p)
		} else if p.out != nil {
			m.warnf("%s cannot take the controls of pet %08X (mover %v)", p.name, pet.ID, pet.Mover() != nil)
		}
	}
}

// possessorWait is how many frames after the control state named the pet the controls wait for possessorApplied before they go
// over anyway. Counted from the make, a pet made long before its control state (D.Va's Call Mech: the mech falls for about 110
// frames, 0x26A n9) left the wait 10 frames: enough near the server, not at an 80 ms round trip, where every such hand-over went
// over by the cap (latency matrix 2026-11-19, DVa_ultimate_2: a 12 m row and a put-back of the pilot before the mech's).
const possessorWait = 120

// possessorApplied reports whether the player's client has stepped their own body into its riding state and past every own
// record that rewinds it to before that state: the client sent a command after its riding start (clientRiding) and after the
// apply (BodyWorld.AppliedAt; one later, when the apply frame is undecided) of the chunks the records of frames before that
// start went out after (ownRecords). A later record
// keeps the riding state: an Attach-held body gets one every tick (ServerMoves). Once the controls go to the pet the client
// no longer steps the body: it stays in the last state it stepped to, or the one
// the last correction rewound it to, with the physics filter of that state.
//
// CODE: the character body's filter pairs it with no character while says no (+0x14D8 or +0x4D0 clear, or
// an active entry of the mover's modifier list +0x500/+0x508, entries of 48 bytes with the frames [+28, +32) and the object
// +40, says no by its slot 15), and leaves the characters out of its include (0x1081) while the character collision (+0x4C6,
// mod index 22) is 0. The body's move and create rebuild it. DATA: D.Va's pilot turns her collision
// off in the riding branch (0x26A n5, n23), and the Attach to her mech (n83) begins with a knock on her (n18: push 6, lift
// 1.15, at least 7 up), which the server corrects for a few frames. LIVE 2026-11-13 (a probe of the pilot's mover): with the
// controls handed over one frame after the last correction (1521..1523), the client's pilot stayed at frame 1523 with her
// collision on and a modifier from 1527 not yet active, and the mech's own client met her as a friendly
// body in 4 of 5 spawns (touch flag 0x20000, pushed 1/64 m a frame against the server's mover, 600-1450 frames a row); in
// the clean spawn her client had stepped her to 1610 with the modifier on. Waiting for the record's own frame was not
// enough: a record of 4806 that went out later rewound her from 4808 after the hand-over. Nor was the server's riding start:
// her client's modifier began at 4783 (the apply frame of the chunk of 4780), and the held record of 4782 rewound her to
// before it. With this wait the hand-over came 20 frames after the pick and 4 move mismatches were left (from about 1450).
// A player with no stream (a bot, a body without owner frames) has nothing to wait for.
func (p *Player) possessorApplied() bool {
	script := p.bodyScript
	if script == nil || script.Stream == nil {
		return true
	}
	if from, off := p.mover.UncollidedFrom(); off && from <= p.pendingFrame && p.driven() == nil {
		// The body met no character before the control state began: the filter is what the wait is for, so its client needs only
		// the chunk that turned the collision off (frame from-1). Echo's Duplicate: 0x19EB n8 begins with the copy's create,
		// 0.1 s before n3, and her Attach (n6) only after the view went over (n172, n174). The wait for that Attach left the
		// copy's body around her camera for 80 ms more on a near server, 170 ms at a 60 ms round trip (live 2026-12-21). D.Va's
		// pilot turns hers off in the frame of the control state itself (0x26A n5), so she waits for her riding start. While the
		// controls drive a pet p.mover is the parked body, whose mods nothing tracks: Echo's collision mod then stands from her Duplicate
		// on, and says nothing of the copy's body that Call Mech or an eject takes the controls from.
		stepped, ok := p.steppedFrom(from - 1)
		return ok && int(p.queue.LastFrame()) > stepped
	}
	riding := p.clientRiding()
	if riding < 0 {
		return false
	}
	after := riding
	for _, r := range p.ownRecords {
		if r[0] < riding { // rewinds the client's body to before its riding state began there
			a, ok := p.steppedFrom(r[1])
			if !ok {
				return false
			}
			after = max(after, a)
		}
	}
	return int(p.queue.LastFrame()) > after
}

// steppedFrom is the client's frame from which its steps have the chunk of a script frame applied: the last command of the
// datagram that acknowledged it, one more when undecided (BodyWorld.AppliedAt); false before it is acknowledged.
func (p *Player) steppedFrom(frame int) (int, bool) {
	a, ok := p.bodyScript.World.AppliedAt(frame)
	if !ok {
		return 0, false
	}
	if a.Undecided {
		a.Frame++
	}
	return a.Frame, true
}

// clientRiding is the client's frame its body's riding state begins in: the first frame of the Attach's hold, which begins where
// the client's modifier does (holdAttached: two frames after the client applied the end that begins it, LIVE probe 2026-11-14
// [3778, -1) against the apply at 3776); with no hold, ridingFrom's chunk applied there; -1 before it is acknowledged.
func (p *Player) clientRiding() int {
	if p.mover != nil {
		if held, ok := p.mover.HeldFrom(); ok && held >= p.pendingFrame {
			return held
		}
	}
	if f, ok := p.steppedFrom(p.ridingFrom()); ok {
		return f
	}
	return -1
}

// ridingFrom is the first frame of the body's riding state: the control state's (pendingFrame), or the start of the Attach
// that holds the body if later. D.Va's attach modifier is active on the client only from the frame it applied n84's end
// (n83's begin), and the server's records of her before that frame rewind her client to before it.
func (p *Player) ridingFrom() int {
	if p.mover != nil {
		if held, ok := p.mover.HeldFrom(); ok {
			return max(p.pendingFrame, held)
		}
	}
	return p.pendingFrame
}

// petThere reports whether the player's client has the pet: its create, and for a pet with a script its full frame too.
func (m *Match) petThere(p *Player, pet *entities.Entity) bool {
	if pet.Script() == nil {
		return p.seen.seen[pet.ID]
	}
	return m.combat.Observers().Has(p, pet.ID)
}

// ownPet sends the client the pet's script as its owner from now on, on the stream of the plain frames and from what it has
// confirmed there, without a new full frame (the C++ server's possess_pets, settled in its session 8; not checked live
// here). The observers send him no plain frame of it while he drives (Player.Drives).
func (m *Match) ownPet(p *Player, pet *entities.Entity) {
	if script := pet.Script(); script != nil {
		if stream := m.combat.Observers().Stream(p, pet.ID); stream != nil {
			if pet.Definition == guidname.EntityMech {
				if eject := script.Comp.Running(0x276); eject != nil {
					// The damage entry queues node 23 past the message's owner context.
					script.Comp.OwnerEffectNodes = map[*graph.Node]bool{eject.Graph.Node(16): true, eject.Graph.Node(30): true}
				}
			}
			script.Own(stream)
		}
	}
}

// releaseControl gives the controls back to the pilot's own body. The pet's buttons are let go, as its script gets no more
// commands. The client is told once, with the hero in all three slots, for the view of the pet ends too: its state is a
// child of the control state and ends right after it. The observers go on with the plain frames for the owner on the same
// stream, as a delta from what he confirmed (the C++ server's
// RemoteSession::adopt; HYPOTHESIS H7 in KNOWN-GAPS). A release inside a command (the Self-Destruct's press) leaves the 44
// to TakeCommands, which first sends the pet's owner frame of that command (releasedPetFrames).
func (m *Match) releaseControl(p *Player) {
	if p.handover != nil && p.handover.pet == nil {
		return // already told
	}
	pet := p.driving // not driven(): the pet can be gone by now
	if script := pet.Script(); script != nil {
		script.ReleaseButtons()
	}
	if p.held.view == pet.ID {
		p.held.view = 0
	}
	// A release under EnvHandover gives the controls back at once all the same (the pet's knock of D.Va's pilot at the eject,
	// 0x26A n18, begins when her body is no longer parked), and only its records wait (releaseAtApply).
	p.releaseAfter = m.handoverAtApply(p)
	if p.releaseAfter {
		p.leaving = p.driving
	}
	if p.inCommand {
		p.released = p.driving
		p.giveBack()
		return
	}
	p.giveBack()
	m.slotsAfterRelease(p)
}

// slotsAfterRelease tells the client the controls are back: at once, or with a handover whose records wait (releaseAfter).
func (m *Match) slotsAfterRelease(p *Player) {
	if p.releaseAfter {
		p.releaseAfter = false
		m.releaseAtApply(p)
		return
	}
	m.tellSlots(p)
}

// viewTellable reports whether the player's client may be told its pending view: once it has the target and has stopped
// playing the death reel.
func viewTellable(p *Player) bool {
	return p.killCamExit == nil && !p.bodyScript.DeathReelInFlight() &&
		(p.held.view == 0 || p.held.view == p.body || p.seen.has(p.held.view))
}

// tellSlots sends the player's client component 44 and nothing else: a transfer of control in the C++ server touched no
// other.
func (m *Match) tellSlots(p *Player) { m.sendSlots(p, nil) }

// sendSlots is tellSlots; with a handover, the 44's acknowledgement marks it arrived (takeHandover makes it then).
func (m *Match) sendSlots(p *Player, h *handover) {
	if p.out == nil || !p.spawned {
		return
	}
	slots := p.possessionSlots()
	if p.held.viewDirty && !viewTellable(p) {
		// a take or release mid-reel keeps the view the client was last told, while the player still holds it (not a pet the
		// release lets go of, nor one the client has lost); else the own body. The pending view waits for settlePossessions.
		slots[1] = p.body
		if v := p.toldView; v != 0 && (v == p.held.control || v == p.held.primary) && p.seen.has(v) {
			slots[1] = v
		}
	} else {
		p.held.viewDirty = false
	}
	p.toldView = slots[1]
	if eventlog.On {
		eventlog.Logf("component 44 of %s (%08X): control %08X view %08X hero %08X", p.name, p.entity, slots[0], slots[1], slots[2])
		if h == nil || h.pet == nil { // a take changes the body when the client took it (takeHandover), a release at once
			eventlog.OwnBody(int(p.queue.LastFrame()), slots[0])
		}
	}
	update := world.NewEntityUpdate(p.entity)
	update.Op = world.OpUpdate
	component := slotsComponent(slots)
	update.Build = func(origin int) (*world.Record, error) { return world.Update(origin, world.Components{component}) }
	if h != nil {
		update.Stream = slotsArrived{h.slotsAck}
	}
	p.out.QueueEntities([]*world.EntityUpdate{update})
}

// handover is a change of the controls the client was sent (component 44) and the server makes once the client took it
// (takeHandover): pet is the body pet they go to, nil for the player's own body; arrived is set when the datagram that carried
// the 44 is acknowledged; sent is the tick it went, for the wait's cap.
type handover struct {
	pet  *entities.Entity
	left *entities.Entity // a release's pet: the client still predicts it, so it gets no record until the 44 came (petMovements)
	*slotsAck
	sent int
}

// slotsAck is what the 44's acknowledgement tells a handover: arrived, and chunk, the last command frame of the chunk that carried
// the 44 (Arrived), 0 before it arrived. It is apart from the handover because the 44's record keeps it (slotsArrived), and the
// kill cam keeps that record (reel.alive.changes): a record that held the handover held its pets, gone ones too, with their
// statescripts.
type slotsAck struct {
	arrived bool
	chunk   int
}

// slotsArrived is told when the 44 of a handover arrives.
type slotsArrived struct{ a *slotsAck }

func (s slotsArrived) Arrived(last int) { s.a.arrived, s.a.chunk = true, last }

// handoverAtApply reports whether a change of the player's controls waits for the client to take it (EnvHandover, not `off`):
// a client's player only, a bot has none. LATENCY 80, 2026-11-20, the 11 take and release rows (D.Va, Echo's Duplicate, the
// RIP-Tire), two runs each way: 34 and 38 maybe rows at the send, 17 and 18 at the acknowledgement, no row worse; 0 ms none either way.
func (m *Match) handoverAtApply(p *Player) bool {
	return p.out != nil && p.bot == nil && m.deps.Settings.Body.Get(bodyscript.EnvHandover, "") != "off"
}

// releaseAtApply tells the client the controls are back on the player's own body. Until it took them its own records go as the
// parked body's (parkedBodyMovement): the client keeps the body's ring a remote body's until then, and predicts from those records
// when it takes it ((body, player) leaves the ring as it is), so it begins from the server's state (the pilot's knock).
func (m *Match) releaseAtApply(p *Player) {
	h := &handover{sent: m.tick, left: p.leaving, slotsAck: &slotsAck{}}
	p.handover, p.leaving = h, nil
	m.sendSlots(p, h)
}

// takeHandover makes the change of the controls the client took, before the commands of the datagram that acknowledged its
// 44: the client's commands of the frames between the 44's send and that datagram drove the body it controlled before, so
// a change made at the send left it no prediction of the new body there (LATENCY 80 matrix 2026-11-19, D.Va's mech entry and
// eject, Echo's Duplicate, the RIP-Tire: no prediction from 2 frames after the send to the acknowledging datagram, 5 of 5
// hand-overs). The transport takes a datagram's acknowledgements before its commands, and the client applies an update before
// the steps of a render frame (driver.BodyWorld.AppliedAt), but the 44 may have come between its steps and its send, which the
// acknowledgement does not tell: the states of that datagram's frames go unsent (unsureUntil, mover.Snapshot.Unsure). A 44 not
// acknowledged in possessorWait ticks is taken all the same.
func (m *Match) takeHandover(p *Player, input []commands.Command) {
	h := p.handover
	if h == nil || !h.arrived && m.tick-h.sent < possessorWait {
		return
	}
	p.handover = nil
	first := int(p.queue.LastFrame()) + 1
	if len(input) > 0 {
		p.unsureUntil = int(input[len(input)-1].Frame)
		if h.chunk != 0 && p.unsureUntil == h.chunk+1 {
			// an undecided apply (driver.BodyWorld.AppliedAt): the client may have taken the 44 after this datagram's commands,
			// so the next frame may still be on the body it left (LIVE 2026-11-20 DVa_ultimate_2 0 ms, run 131533: the pilot
			// held at 1962, the first record after the eject's 44)
			p.unsureUntil++
		}
	}
	switch {
	case h.pet == nil:
		p.giveBack()
	case h.pet.Gone() || p.held.control != h.pet.ID || !p.takeControl(h.pet):
		m.warnf("%s cannot take the controls of pet %08X after the client took them", p.name, h.pet.ID)
		m.tellSlots(p)
		return
	default:
		m.logf("%s takes the controls of pet %08X (definition %X)", p.name, h.pet.ID, h.pet.Definition)
		m.ownPet(p, h.pet)
	}
	if mv, _ := p.steered(); mv != nil {
		// its history before is the set's frames, which the client never predicted on this body: the first record is of a
		// command after the datagram's (correction.SnapshotFor takes the newest frame up to the tick, and the commands run ahead of it)
		mv.Corrected, mv.HasCorrected = max(p.unsureUntil, first-1), true
	}
	if eventlog.On && h.pet != nil {
		eventlog.OwnBody(first, p.possessionSlots()[0])
	}
}

// retireBodyPets ends what a body had for its player when it goes, by a hero change, a respawn or a leave: the controls
// come back, no hand-over is left waiting, and the body pets he made are destroyed, as in the C++ server. Component 44 of a
// body that follows is for the caller to send.
func (m *Match) retireBodyPets(p *Player) {
	p.pending, p.handover, p.releaseAfter, p.leaving = nil, nil, false, nil
	p.giveBack()
	if m.made == nil {
		return
	}
	for _, e := range m.made.Entities() {
		if e.Body && e.Master == p.entity {
			m.made.DestroyEntity(p.entity, e.ID)
		}
	}
}
