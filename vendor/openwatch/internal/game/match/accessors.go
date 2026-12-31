// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/bits"
	"openwatch/internal/game/combat"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/stats"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// Slot implements observers.Viewer.
func (p *Player) Slot() int { return p.slot }

// PlayerEntity implements combat.Combatant: the player's own entity.
func (p *Player) PlayerEntity() uint32 { return p.entity }

// PetTeamWord is the team word (component 26) of the pets the player's projectiles leave: the team bit, as madeHost.Filter
// gives the entities the player's graphs make.
func (p *Player) PetTeamWord() uint64 { return p.teamBit() }

// Ready implements observers.Viewer: the client is connected and the player has spawned.
func (p *Player) Ready() bool { return p.out != nil && p.spawned }

// Seen implements observers.Viewer.
func (p *Player) Seen(body uint32) bool { return p.seen.seen[body] }

// Tracks implements observers.Viewer.
func (p *Player) Tracks(body uint32) bool { return p.seen.has(body) }

// SeenBodies implements observers.Viewer with the player's list itself, not a copy: its one reader walks it once a tick and keeps
// nothing.
func (p *Player) SeenBodies() []uint32 { return p.seen.order }

// Queue implements observers.Viewer.
func (p *Player) Queue(updates ...*world.EntityUpdate) {
	if p.out != nil {
		p.out.QueueEntities(updates)
	}
}

// Connected implements projectiles.Player and combat.Combatant: the player is in the game, its client connected or the
// server playing it (a hero bot, which nothing is queued for). Ready is the client's alone.
func (p *Player) Connected() bool { return p.out != nil || p.bot != nil }

// Body implements projectiles.Player: the current body entity.
func (p *Player) Body() uint32 { return p.body }

// HasBody implements projectiles.Player.
func (p *Player) HasBody() bool { return p.hasBody }

// Script implements projectiles.Player and observers.Body: the body's statescript, nil when it has none.
func (p *Player) Script() *driver.BodyScript { return p.bodyScript }

// Carried implements combat.Carried: the Attach of some graph holds the body on another entity now.
func (p *Player) Carried() bool {
	return p.bodyScript != nil && p.bodyScript.World != nil && p.bodyScript.World.Carried > 0
}

// AnswersRoom implements combat.RoomAnswerer: the body's statescript runs the mode's body script (modeBody), whose PhaseOut
// keeps enemies' strikes off it in its own room.
func (p *Player) AnswersRoom() bool { return p.modeBody }

// Feet implements projectiles.Player.
func (p *Player) Feet() [3]float64 { return p.mover.Position }

// seenView is a shooter's view while its volley's launch fields are evaluated (Player.EvaluateAsSeen): the tick its client drew
// the other entities at, and its own body, which stands where it is now.
type seenView struct {
	tick   float64
	self   uint32
	viewer *Player
}

// EvaluateAsSeen implements combat.SeenEvaluator: while f runs, the match's facts of every other entity (searchWorld.Facts, and
// so the hard points an expression asks) are where the player's client drew them at viewTick.
func (p *Player) EvaluateAsSeen(viewTick float64, f func()) {
	m := p.m
	saved := m.seenAt
	self := p.body
	if d := p.driven(); d != nil {
		self = d.pet.ID // the body the client predicts, which it does not draw from records
	}
	m.seenAt = &seenView{tick: viewTick, self: self, viewer: p}
	defer func() { m.seenAt = saved }()
	f()
}

// StepKept implements combat.PoseKeeper.
func (p *Player) StepKept(back int) (combat.KeptStep, bool) {
	mv, _ := p.steered()
	if mv == nil {
		return combat.KeptStep{}, false
	}
	history := mv.History()
	if back >= len(history) {
		return combat.KeptStep{}, false
	}
	s := &history[len(history)-1-back]
	return combat.KeptStep{Frame: s.Frame, Break: s.Break, Feet: s.Position}, true
}

// EyeKept implements combat.PoseKeeper: older and newer are steps StepKept gave.
func (p *Player) EyeKept(older, newer int, share float64) float64 {
	mv, _ := p.steered()
	history := mv.History()
	last := len(history) - 1
	return mv.EyeHeightOf(&history[last-older], &history[last-newer], share)
}

// NewestFrame implements projectiles.Player: the newest command frame the client sent, 0 before the first.
func (p *Player) NewestFrame() int { return int(p.queue.LastFrame()) }

// Entity implements observers.Body: the body's entity id.
func (p *Player) Entity() uint32 { return p.body }

// PlayerSlot implements observers.Body.
func (p *Player) PlayerSlot() int { return p.slot }

// TraceSnapshot implements observers.SnapshotTracer: the states the other clients are sent of a hero bot's body go to the state
// trace, which otherwise notes only owner frames, and a bot has no owner client. A client's body is left out: its owner snapshot
// holds states the observers' does not, so noting both in one trace would log them starting and stopping every tick.
func (p *Player) TraceSnapshot(snap *driver.Snapshot) {
	if p.bot != nil && p.bodyScript != nil {
		p.bodyScript.NoteSnapshot(snap)
	}
}

// NoHealthComponent implements combat.HealthlessBody: an NPC body whose definition holds no health component.
func (p *Player) NoHealthComponent() bool { return !p.m.bodyHas(p, healthClass) }

// ServerShooter marks a body with no predicting client: a hero bot, whose shots go to every client as server projectiles with a
// shot record, and whose ring volleys are laid as the other clients lay them (projectiles.ServerShooter; after upstream's pull
// request #79, Xref's `Player.ServerShooter`).
func (p *Player) ServerShooter() bool { return p.bot != nil }

// Crouched implements combat.Combatant.
func (p *Player) Crouched() bool { return p.mover.Crouched() }

// BodyGUID implements combat.Combatant.
func (p *Player) BodyGUID() uint64 { return p.ownBodyGUID() }

// Quanta implements combat.Combatant.
func (p *Player) Quanta() int { return p.quanta }

// Stats implements combat.Combatant.
func (p *Player) Stats() *stats.Record { return p.stats }

// Fire implements combat.Combatant.
func (p *Player) Fire() *onfire.Tracker { return p.fire }

// Pools implements combat.Combatant.
func (p *Player) Pools() [3]float64 { return p.pools() }

// Steered is the mover and the statescript the player's controls act on: the pet's they drive, else the own body's
// (combat's steeredScript reads it).
func (p *Player) Steered() (*mover.Mover, *driver.BodyScript) { return p.steered() }

// QueueReliable implements combat.Combatant.
func (p *Player) QueueReliable(id uint32, value jamcodec.Message) {
	if p.out != nil {
		p.out.QueueReliable(id, value)
		return
	}
	if p.bot != nil && reelMessage(id) {
		// a bot has no game, but a reel seen from it shows what its client would have been given (its kill cam's hit markers and
		// kill notice: cutReel); the views keep them as a player's reelTap does
		p.m.reels.Say(p.reelKey(), p.m.tick, reel.Said{ID: id, Value: value})
	}
}

// QueuePiece implements reel.Sender: a replay piece datagram to the player's game.
func (p *Player) QueuePiece(body []byte, urgent bool) {
	if out, ok := p.out.(interface{ QueuePiece([]byte, bool) }); ok && p.out != nil {
		out.QueuePiece(body, urgent)
	}
}

// ModeCMFD implements combat.Combatant: the command clock of the mode entity's owner frame.
func (p *Player) ModeCMFD() int { return p.modeScript.NextCMFD(p.m.newestFrame(p)) }

// QueueModeFrame implements combat.Combatant: the game mode entity's statescript frame; the match keeps that stream.
func (p *Player) QueueModeFrame(frame *bits.Writer) {
	if p.out != nil && p.queuePracticeModeFrame(frame) {
		return
	}
	if p.out != nil && p.handWrittenMode() {
		p.out.QueueEntities([]*world.EntityUpdate{p.modeScript.FullFrame(frame)})
		if p.m.deps.Settings.StateTrace {
			// The tracer reads snapshots, and a frame built by hand (combat.ModeFrame) has none. One line is enough for it: its
			// states are always the same (6 and 21 of graph 0x13C0 on the Practice Range).
			p.m.modeTraceLog("[script] [frame %d] entity 0x%X sends the hand-built mode frame to %s", p.m.modePlay.frame, GameModeEntity, p.name)
		}
	}
}

// Track implements entities.Viewer: the client has the body (seen: from an earlier frame).
func (p *Player) Track(body uint32, seen bool) {
	p.seen.add(body, seen)
	delete(p.fog.pairs, body) // its create put it where it is now
}

// Untrack implements entities.Viewer.
func (p *Player) Untrack(body uint32) {
	p.seen.remove(body)
	delete(p.bodyViews, body)
	delete(p.fog.pairs, body)
}
