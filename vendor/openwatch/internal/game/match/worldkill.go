// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "openwatch/internal/game/world"

// WorldKillKind is kind bit 17 of a body's filter word (component 26): the server's mark of a body that may not be brought
// back where it lies. Its readers in the data are all of that kind: the hero body graph 0x1C7 holds 653 CanResurrect (n290) only
// while its own body fails the filter of kinds 0x20000 (n276), and every resurrect search leaves a body with the bit out (none-of
// m_rejectBitmask = 0x20000: Mercy's 0xCA n90, its PvE twins 0x2ECF and 0x2EE4 n823, besides CanResurrect and the dead bit; their allied
// hero searches 0x2ECF and 0x105C n686 too). The client never sets the bit: the word's only client writers are the component 26
// update and (the team bits and bit 29), and no field of the 1,167
// entity definitions holds a kind bit (client_constants_174.json entities.kind), so the word the server sends is the only source.
// HYPOTHESIS (s92): the server sets it on a body the world kills (Combat.KillByWorld: a kill volume, an out-of-world solid, a fall
// out of the map; the engine's self-kill 0x0C04, tag 0x4358, has no other sender to tell it apart) and the new body of a respawn
// starts without it; refuted by a retail Mercy resurrecting a teammate who fell off the map. A body the world kills stays out of
// every Resurrect (s75: "resurrected onto the death plane and dies again"); the PvE downs (0x125E) revive at their own last safe
// ground (#10384e) and ask no kind bit.
const WorldKillKind uint64 = 0x20000

// worldKilledNow reports whether the player's body is dead from the world's kill, so its word carries WorldKillKind.
func (p *Player) worldKilledNow() bool {
	return p.worldKilled != 0 && p.worldKilled == p.body && p.m != nil && p.m.combat.IsDead(p)
}

// killByWorld is the world's kill of the player (Combat.KillByWorld) that marks the body WorldKillKind and sends every client that
// has the body its new word.
func (m *Match) killByWorld(p *Player) bool {
	// marked before the kill: the death's own message may run 0x1C7 at once, whose n276 tests the body's own word (BodyWorld.Filter,
	// which the entity filters on the body itself read) then
	was := p.worldKilled
	p.worldKilled = p.body
	var filter uint64
	if p.bodyScript != nil {
		if filter = p.bodyScript.World.Filter; filter != 0 {
			p.bodyScript.World.Filter = filter | WorldKillKind
		}
	}
	if !m.combat.KillByWorld(p) {
		p.worldKilled = was
		if p.bodyScript != nil {
			p.bodyScript.World.Filter = filter
		}
		return false
	}
	m.sendBodyWord(p)
	return true
}

// markWorldKilled marks a dead body WorldKillKind where the world would have killed it (a body that fell out of bounds after its
// death, stepKillVolumes) and sends every client that has the body its new word.
func (m *Match) markWorldKilled(p *Player) bool {
	p.worldKilled = p.body
	if p.bodyScript != nil && p.bodyScript.World.Filter != 0 {
		p.bodyScript.World.Filter |= WorldKillKind
	}
	m.sendBodyWord(p)
	return true
}

// movedOffWorldKill lets go of WorldKillKind on a dead body the graphs moved (driver.BodyWorld.Teleport, objectHost.MoveTo) onto safe ground: it no longer
// lies where the world killed it. The move is a mission down's (0x125E n420 puts a body that went down where STUConfigVarIsPositionOnMainPathIsland is false
// on the last safe ground #10384e) and the data's very next node, n424, holds 653 CanResurrect on it, which 0x1C7's n276 would deny
// a body with the bit; so the resurrect searches (none-of 0x20000: Mercy's PvE 0x2ECF and 0x2EE4 n823) take it there (s94).
// HYPOTHESIS as the bit's own (worldkill.go, s92): it marks the place, not the body; refuted by a retail Mercy unable to resurrect
// a teammate the world downed in a mission after the body was moved back.
func (m *Match) movedOffWorldKill(p *Player) {
	if !p.worldKilledNow() || !m.bodySafeGround(p.mover.Position) {
		return
	}
	p.worldKilled = 0
	if p.bodyScript != nil {
		p.bodyScript.World.Filter &^= WorldKillKind
	}
	m.sendBodyWord(p)
}

// sendBodyWord sends the player's body word (component 26, bodyWordFor) to every client that has the body, its own among them.
func (m *Match) sendBodyWord(p *Player) {
	if !p.hasBody {
		return
	}
	for _, viewer := range m.players {
		if !viewer.Ready() || (viewer == p && !m.clientHasBody(p, p)) || (viewer != p && !viewer.seen.seen[p.body]) {
			continue
		}
		m.sendBodyWordTo(p, viewer)
	}
}

// sendBodyWordTo sends one client that has the player's body its word.
func (m *Match) sendBodyWordTo(p, viewer *Player) {
	word := p.bodyWordFor(viewer)
	update := world.NewEntityUpdate(p.body)
	update.Op = world.OpUpdate
	update.Build = func(origin int) (*world.Record, error) {
		return world.Update(origin, world.Components{{Index: 26, Values: []any{word}}})
	}
	viewer.Queue(update)
}
