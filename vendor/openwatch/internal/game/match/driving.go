// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/driver"
)

// Driving a pet as a pilot drives a mech. The player's own body is only parked: p.body, p.mover and p.bodyScript go on
// meaning the hero's own, because the slots of component 44, what the other clients see and the messages a pet sends its
// master all count on that. What has to know of the pet under the controls asks for it: TakeCommands; combat, for where a
// shot starts and points and whom a hit is on; the entity set (Entity.Driven); the owner's frames of the pet (petFrames,
// while the observers pass over it by Drives); and correctionPlayer.
//
// possession.go decides who has the controls (settlePossessions) and calls takeControl and giveBack. The graph of the
// parked body still says where that body is (parkedCommand): an Attach takes it along with the pet at every command, and
// its TeleportTo begins where the pet is, which is how the pilot is set down.

// drive is the pet under a player's controls.
type drive struct {
	pet        *entities.Entity
	mover      *mover.Mover
	script     *driver.BodyScript // nil for a definition with no statescript
	definition uint64
}

// driven is the pet the player's controls drive now; nil for none.
func (p *Player) driven() *drive {
	pet := p.driving
	if pet == nil || pet.Gone() || pet.Mover() == nil {
		return nil
	}
	return &drive{pet: pet, mover: pet.Mover(), script: pet.Script(), definition: pet.Definition}
}

// steered are the mover and the script the player's commands go to: the driven pet's, else the own body's.
func (p *Player) steered() (*mover.Mover, *driver.BodyScript) {
	if d := p.driven(); d != nil {
		return d.mover, d.script
	}
	return p.mover, p.bodyScript
}

// heroMover is the mover of an entity its client poses as a hero's walking body: a player's own body, or the pet the controls drive
// whose set has the biped updater (Echo's copy); nil for any other.
func (m *Match) heroMover(entity uint32) *mover.Mover {
	for _, p := range m.players {
		if p.gone || !p.hasBody {
			continue
		}
		if p.body == entity {
			return p.mover
		}
		if d := p.driven(); d != nil && d.pet.ID == entity && m.deps.Models.HasBipedUpdater(d.definition) {
			return d.mover
		}
	}
	return nil
}

// bodyGUID is the 003 definition of the body under the controls, the driven pet's before the own (ownBodyGUID): the mover's
// values, the climb and the eye height come from it.
func (p *Player) bodyGUID() uint64 {
	if d := p.driven(); d != nil {
		return d.definition
	}
	return p.keyedBodyGUID()
}

// takeControl puts a pet under the player's controls: from now on the commands drive its mover and its script, and the
// entity set leaves both alone. False for an entity that cannot be driven.
func (p *Player) takeControl(pet *entities.Entity) bool {
	if pet == nil || !pet.Body || pet.Gone() || pet.Mover() == nil {
		return false
	}
	p.giveBack()
	pet.Mover().Unstepped() // a pet driven before: the set stepped it since
	p.driving, pet.Driven, pet.Possessed = pet, true, true
	pet.WordChanged()
	if s := pet.Script(); s != nil && s.World.Filter != 0 {
		s.World.Filter |= p.m.petKind(pet)
	}
	return true
}

// giveBack returns the controls to the player's own body. If the pet is still there, the entity set steps it again.
func (p *Player) giveBack() {
	if p.driving != nil {
		p.driving.Driven = false
		p.driving.WordChanged() // its word loses the player kind (petKind)
		if s := p.driving.Script(); s != nil {
			s.World.Filter &^= PlayerKind
		}
		if mv := p.driving.Mover(); mv != nil {
			// the set steps it again, on its own frames: its last command was the player's, whose frames are not the set's, and
			// the frames between are no frames of its own (Mover.Step would run up to 64 of them at once: the mech dropped 4 m
			// in the tick of a mid-air Self-Destruct)
			mv.Unstepped()
		}
		delete(p.m.lateShown, p.driving.ID)
		// not after a pause in the commands, unless one lets go: the others see it as it is now already (shownIn), and a kept record would
		// take it back
		if n := len(p.shownRing); n > 0 && p.shownRing[n-1].body == p.driving.ID && !p.driving.Gone() &&
			(p.inCommand || p.shownRing[n-1].frame >= p.m.tick-p.m.shownDelay()) {
			if p.m.lateShown == nil {
				p.m.lateShown = map[uint32]*lateRecords{}
			}
			p.m.lateShown[p.driving.ID] = &lateRecords{ring: slices.Clone(p.shownRing), by: p} // keepLate goes on from it
			if p.inCommand {
				p.m.keepLate(p.driving) // the step of the command that lets go, which keepShown would have kept after it
			}
		}
		if p.mover != nil {
			p.mover.Unstepped() // the commands went to the pet: the next one is no frame jump of this body's
		}
	}
	p.driving = nil
}

// Drives implements observers.Driver: the player drives this body, so his client has its frames as the owner (petFrames).
func (p *Player) Drives(body uint32) bool { return p.driving != nil && p.driving.ID == body }

// MastersPet implements observers.PetMaster: the entity is a made entity whose definition holds a STUPetComponent and whose
// master is the player, its body or the player entity (the client checks the pet's master id alone, not its maker,
// and not through the body the player controls now), whose master's client shows an effect parented to it
// (observers.playsFor).
func (p *Player) MastersPet(entity uint32) bool {
	if p.m == nil || p.m.made == nil {
		return false
	}
	e := p.m.made.Get(entity)
	return e != nil && e.Record.Has(petComponent) && e.Master != 0 && (e.Master == p.body || e.Master == p.entity)
}

// petFrames sends the driven pet's frames of this tick to its driver as the owner (driver.BodyScript.Own); none before the
// pet's script has a stream of that client. A failure is logged and ends the pet's script, as stopBodyScript ends a body's;
// the controls stay on the pet.
func (m *Match) petFrames(p *Player) {
	d := p.driven()
	if d == nil || d.script == nil {
		return
	}
	if eventlog.On && m.tick%30 == 0 {
		mv := d.mover
		eventlog.Logf("driven pet %08X of %s at=%.3f,%.3f,%.3f v=%.3f,%.3f,%.3f last command %d", d.pet.ID, p.name, mv.Position[0], mv.Position[1], mv.Position[2], mv.Velocity[0], mv.Velocity[1], mv.Velocity[2], p.queue.LastFrame())
	}
	m.queuePetFrames(p, d.pet, d.script)
}

// releasedPetFrames is the owner frame of the command in which the controls left the pet, sent before the 44 and before the
// set steps the pet on its own frames. Without it the pet's next chunk was a plain delta that carried what that command did
// with the owner's CmFD still at the command before, so the client undid its own record of the command and played the
// server's state over it. LIVE 2026-11-13 kit_dva: the Self-Destruct's press at command 39547 ejects the pilot in that
// command; the mech's 0xB2F state 9 (n28) and its #342 = 0 came in a chunk read at CmFD 39546, one real row each run.
func (m *Match) releasedPetFrames(p *Player, pet *entities.Entity) {
	if script := pet.Script(); script != nil && p.out != nil && !pet.Gone() {
		m.queuePetFrames(p, pet, script)
	}
}

// queuePetFrames queues the owner frames of a pet's statescript to the player whose controls drive it, or drove it until
// this command.
func (m *Match) queuePetFrames(p *Player, pet *entities.Entity, script *driver.BodyScript) {
	frames, err := script.Frames()
	if err != nil {
		m.warnf("%s's driven pet %08X statescript failed: %v", p.name, pet.ID, err)
		m.petFailed(p, script, err)
		return
	}
	p.out.QueueEntities(frames)
	if ownerFramesBuilt != nil {
		ownerFramesBuilt(p, script)
	}
}

// Driving implements combat.Driver.
func (p *Player) Driving() (combat.Drive, bool) {
	d := p.driven()
	if d == nil {
		return combat.Drive{}, false
	}
	return combat.Drive{Entity: d.pet.ID, Feet: d.mover.Position, Body: d.definition, Crouched: d.mover.Crouched(),
		Script: d.script, Mover: d.mover}, true
}

// SteeredShooter implements projectiles.Steerer: the driven pet and its statescript, whose volleys the controls fire.
func (p *Player) SteeredShooter() (uint32, *driver.BodyScript, bool) {
	d := p.driven()
	if d == nil || d.script == nil {
		return 0, nil, false
	}
	return d.pet.ID, d.script, true
}

// parkedCommand runs a command frame on the script of the own body while its player drives a pet. No button and no input
// goes in: the frame keeps the time of its states, and the body stays where it is unless its graph moves it (the move is
// the parked body's, not the driven pet's: the loop that called this takes the steered script's). datagram is the last command
// frame of the command's datagram (driver.Command.Datagram).
func (m *Match) parkedCommand(p *Player, command commands.Command, datagram int) {
	if p.bodyScript == nil {
		return
	}
	defer m.scriptFailed(p, p.bodyScript)
	position := p.mover.Position
	p.bodyScript.Run(driver.Command{Frame: int(command.Frame), Datagram: datagram, Follows: int(command.Follows), Position: &position})
	if moved, ok := p.bodyScript.TakeMove(); ok { // the graph moved the parked body (a TeleportTo)
		p.mover.Relocate(moved)
	}
	m.holdAttached(p.mover, p.bodyScript, p) // an Attach holds the parked body on its parent (attached.go)
}

// BodyMover implements combat.Bodied: the mover a knockback pushes when the player's own body is named. While a pet is
// driven the player as a target is the pet, whose mover is combat.Drive's, so the parked body moves only for a push at
// itself.
func (p *Player) BodyMover() *mover.Mover { return p.mover }
