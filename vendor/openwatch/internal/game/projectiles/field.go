// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package projectiles

import (
	"openwatch/internal/game/eventlog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
)

// field opens the Biotic Field where and when its canister met the floor (FieldLanded): 0x257 n109's landing spec
// (STUStatescriptWeaponProjectileSpawn, entity 0x3DC) has m_spawnOnFloorContact set, and a landing spec spawns on its contact
// (combat.leave, s159). The other clients get it then; the shooter's own client once his canister is confirmed (its create is
// parented to that canister), at once when he has none (a Local shot). Before, it opened a fixed 12 ticks (0.2 s) after the
// confirmation at the shooter's feet: about 11 ticks after the landing plus the report's round trip (s162, user: the heal pad
// delays its placement).
func (p *Projectiles) field(shot *Shot, tick int) error {
	if !shot.HasField {
		if !shot.Landed {
			if tick >= shot.Frame+shot.Bound+p.t.ReleaseMargin {
				return p.end(shot, tick, false) // its canister never came down
			}
			return nil
		}
		shot.FieldTick, shot.HasField, shot.Where = shot.LandedTick, true, shot.LandedAt
		p.logField(shot)
	}
	// Every tick, not only at the landing: a client that connects or spawns while the field stands gets its create then (s173;
	// before, a late joiner never saw an open field). openField skips the clients that have it.
	p.openField(shot, false)
	if !shot.OwnerField {
		// The shooter's client gets it in the landing tick too (s173): parented to his canister when its confirmation came
		// already, else placed where the server's canister met the floor. Before, it waited for the confirmation (one round
		// trip after the landing). The client does not make the landing entity itself: its only reader of the spawn record's
		// landing spec (+0xA8) in the projectile code is (projectile component +0x178 +0xA8, handed to a vcall
		// +0x150 of the object), called only from the sweep's entity-contact loop (gated by the record byte
		// +0x7E, "has a landing spec"); no world-contact path reads it, so a
		// floor-contact field is the server's create on every client, the owner's included.
		shot.OwnerField = true
		p.openField(shot, true)
	}
	seconds := float64(tick-shot.FieldTick) * FrameMS / 1000
	if seconds >= FieldSeconds {
		return p.end(shot, tick, false)
	}
	if !shot.Faded && seconds >= FadeSeconds {
		shot.Faded = true
		for _, arrival := range shot.Arrivals {
			arrival.send()
		}
	}
	p.cfg.Heal(shot.Player, FieldCentre(shot), HealRadius, HealPerSecond*FrameMS/1000)
	return nil
}

// FieldLanded is told the server's canister of a Biotic Field shot ended at at in tick: the field opens there (field).
// up is the surface's normal when the landing spec orients its entity to it (m_orientToHitNormal), zero for upright.
func (p *Projectiles) FieldLanded(shot *Shot, at, up Vec, tick int) {
	if shot.Spawn != guidname.EntityField || shot.Landed {
		return
	}
	shot.Landed, shot.LandedTick, shot.LandedAt, shot.LandedUp = true, tick, at, up
}

// FieldCentre is where the field heals around.
func FieldCentre(shot *Shot) Vec { return Vec{shot.Where[0], shot.Where[1] + HealUp, shot.Where[2]} }

// openField puts the field entity on the shooter's client (own) or on every other one: on the owner's parented to each
// canister id (its client puts it on its own canister), unparented where none was confirmed (a Local shot); on the others at
// where the canister met the floor, the shooter's reels among them (reels.go: no canister flies in a replay).
// A client that has it already (FieldIDs names its slot) gets no second one.
func (p *Projectiles) openField(shot *Shot, own bool) {
	var components world.Components
	haveComponents := false
	for _, viewer := range p.viewers(shot.Player) {
		if !viewer.Connected() || !viewer.Spawned() || (viewer.Slot() == shot.Player.Slot()) != own || hasField(shot, viewer.Slot()) {
			continue
		}
		if !haveComponents {
			components = p.FieldComponents(shot.Player)
			haveComponents = true
		}
		type parent struct {
			id  uint32
			has bool
		}
		parents := []parent{{}}
		if own && len(shot.Created) > 0 {
			parents = nil
			for _, id := range shot.Created {
				parents = append(parents, parent{id, true})
			}
		}
		for _, par := range parents {
			entity := uint32(FieldFirst + p.nextField%FieldSpan)
			p.nextField++
			shot.FieldIDs = append(shot.FieldIDs, [2]uint32{uint32(viewer.Slot()), entity})
			out := to(viewer, shot.Player)
			arrived := &fieldArrived{p: p, shot: shot, viewer: out, stream: statescript.NewStream(entity)}
			create := world.NewEntityUpdate(entity)
			create.Op, create.Build = world.OpCreate, FieldCreate(par.id, par.has, shot.Where, shot.LandedUp, components)
			create.Stream = arrived
			out.Queue(create)
			if arrivesAtOnce(viewer) {
				arrived.Arrived(0) // the shooter's reels: no transport acks the create
			}
		}
	}
}

// hasField reports whether the client in slot has a create of the shot's field (FieldIDs).
func hasField(shot *Shot, slot int) bool {
	for _, id := range shot.FieldIDs {
		if id[0] == uint32(slot) {
			return true
		}
	}
	return false
}

// logField notes the field's opening once, in the event log (as a made pet's create) and the match log.
func (p *Projectiles) logField(shot *Shot) {
	components := p.FieldComponents(shot.Player)
	logged := make([]eventlog.PetComponent, len(components))
	for i, c := range components {
		logged[i] = eventlog.PetComponent{Index: c.Index, Value: c.Values[0]}
	}
	eventlog.PetCreate(guidname.EntityField, logged)
	p.cfg.Log.Infof("[game] %s: %s's Biotic Field opened", p.cfg.Arena.Label(), shot.Player.Name())
}

// fieldArrived is the field entity's create arriving: its graph's frame goes, and again when it fades.
type fieldArrived struct {
	p      *Projectiles
	shot   *Shot
	viewer Player
	stream *statescript.Stream
	done   bool
}

// Arrived is the transport's ack of the field entity's create.
func (f *fieldArrived) Arrived(int) {
	if f.done {
		return
	}
	f.done = true
	f.shot.Arrivals = append(f.shot.Arrivals, f)
	f.send()
}

func (f *fieldArrived) send() {
	if !f.viewer.Connected() {
		return
	}
	frame, err := FieldFrame(f.p.cfg.Encoder, f.p.cfg.Graphs, f.shot.Faded)
	if err != nil {
		f.p.cfg.Log.Warnf("[game] the field's frame failed: %v", err)
		return
	}
	f.viewer.Queue(f.stream.FullFrame(frame))
}

// FieldComponents are the field entity's create components, as a made pet's (entities.Entity.Create): 03DC.003 holds an
// STUPetComponent (and no health component, so no kind bits), so its create carries its master's team bit (component 26)
// and its pet master, the shooter's player entity (component 72). The client builds an entity's team from the component 26
// word alone and the field's ring (0258 n7, Effect 0B06 with no
// team colour of its own) is drawn by the field's own team against the viewer's: a create with no components left the field
// teamless on every client (user report 2026-10-31: the field's ally/enemy tint was wrong). None when the config gives no
// PetMaster or the shooter has none.
func (p *Projectiles) FieldComponents(shooter Player) world.Components {
	if p.cfg.PetMaster == nil {
		return nil
	}
	word, master, ok := p.cfg.PetMaster(shooter)
	if !ok {
		return nil
	}
	components := world.Components{{Index: 26, Values: []any{word}}, {Index: 72, Values: []any{master}}}
	if runtime.TeamOf(word) == runtime.FreeForAllTeam { // the owner's group, as a made pet's (entities.Entity.Create)
		components = append(components, world.Component{Index: world.GroupComponent, Values: []any{master}})
	}
	return components
}
