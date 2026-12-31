// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/world"
)

// ownHullLead is how many passes the create of a hull made around a player waits on that player's client behind the word that keeps
// the two apart (settleOwnHulls). The client takes the word's category at its next step, so
// a create in the same datagram pairs first (cr6 run 20261102-190748: word and create together, one step of 1.15 m); two
// passes leave room for one datagram bunched with the next.
const ownHullLead = 2

// settleOwnHulls keeps a player's client from pairing the player's capsule with a hull made around it, as Cryo-Freeze's block 0x90B
// (0x623 n0 Attach on Mei) and Freezethaw's 0x3D10 (0x1A5A n111) stand around their parents. CLIENT, VERIFIED: nothing in the
// contact tells her from a foe, so the solver
// takes her out by the contact's depth, 1.19 m along a face, while the server has her still; a hull held on her then follows and she
// runs. Bit 28 of her word fails that pair, since 0x558 has no 2, and leaves the
// floor, whose mask holds it.
//
// INFERRED ROUTE, NOT A STOCK FACT: no node or data sets bit 28 for this, and what stock does to spare her is not found (cr1-cr6). It
// goes to the player's own client alone, from before the hull's create until after its destroy; 's readers see a spectator on that
// client for that long. Other clients have the hull as before: it stops them.
func (m *Match) settleOwnHulls() {
	for _, p := range m.players {
		if p.ownHullBody != 0 && p.ownHullBody != p.body {
			p.ownHullBody, p.ownHullHeld, p.ownHullOff = 0, nil, 0 // a new body: its create has the plain word
		}
		if p.ownHullBody != 0 {
			m.endOwnHull(p)
			continue
		}
		if !p.hasBody || p.gone {
			continue
		}
		hull := m.ownHull(p)
		if hull == nil {
			continue
		}
		p.ownHullBody, p.ownHullID, p.ownHullOff = p.body, hull.ID, 0
		p.ownHullHeld = map[uint32]int{}
		if !p.Tracks(hull.ID) {
			p.ownHullHeld[hull.ID] = m.tick + ownHullLead
		}
		m.sendOwnHullWord(p, spectatorBit)
	}
}

// endOwnHull takes the bit off once the hull has left the player's client, not when its Attach ends: the state ends ahead of the
// entity, and a word that goes first pairs her with the hull still there (run 20261103-000958: touch and 1.19 m at press + 252 frames,
// the Cryo's end, both times, then one correction). The word follows the destroy by the same lead as the create follows the word.
func (m *Match) endOwnHull(p *Player) {
	if e := m.made.Get(p.ownHullID); (e != nil && !e.Gone()) || p.Tracks(p.ownHullID) {
		return
	}
	if p.ownHullOff == 0 {
		p.ownHullOff = m.tick + ownHullLead
	}
	if m.tick >= p.ownHullOff {
		m.sendOwnHullWord(p, 0)
		p.ownHullBody, p.ownHullHeld, p.ownHullOff = 0, nil, 0
	}
}

// ownHull is a made entity whose static hull stands around the player's body, held there by an Attach of its own statescript.
func (m *Match) ownHull(p *Player) *entities.Entity {
	facts, known := (searchWorld{m}).Facts(p.body)
	if !known {
		return nil
	}
	for e := range m.made.Each() { // asked for every player every tick
		if e.Body || e.Gone() || e.Unshown() {
			continue
		}
		script := e.Script()
		if script == nil {
			continue
		}
		for _, a := range nodes.ActiveAttachments(script.Comp) {
			if a.Parent == p.body && m.heldInsideItsOwnHull(e, facts.Position) {
				return e
			}
		}
	}
	return nil
}

// sendOwnHullWord tells the player's client its own body's word. It is lost with its datagram at the cost of the push, so it goes again.
func (m *Match) sendOwnHullWord(p *Player, extra uint64) {
	if !p.Ready() {
		return
	}
	word := p.teamBits() | p.kindBits() | extra
	update := world.NewEntityUpdate(p.body)
	update.Op = world.OpUpdate
	update.Resend = true
	update.Build = func(origin int) (*world.Record, error) {
		return world.Update(origin, world.Components{{Index: 26, Values: []any{word}}})
	}
	p.Queue(update)
}

// HoldsBack implements entities.BackHolder for an own hull or a predicted projectile.
func (p *Player) HoldsBack(entity uint32) bool {
	until, held := p.ownHullHeld[entity]
	return (held && p.m.tick < until) || p.m.combat.Projectiles().HoldsOwnerCreate(p, entity)
}
