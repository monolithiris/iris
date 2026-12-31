// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

// concealBit is bit 8 of component 26, the filter word of a body (the client's component 0x19, +0x58): the body is hidden
// from every viewer that is not friendly to it. The client decides at 0xc1db30 whether a viewer may see an entity, for
// STUConfigVarIsEntityInvisible and for the pass 0x7ee5b0 that hides models. It looks at bits 8 and 9 before anything else,
// and with neither of them set an Invisible state (STUStatescriptStateInvisible) hides nothing. Bit 8 lets the friendly
// through (0xc1c0e0; a second test of the viewer, 0xc1ecd0, can also pass and is not studied). The concealing state itself
// does not run on clients (nodes.concealClass), so an enemy's client learns of it by this bit alone.
const concealBit = 0x100

// concealAllBit is bit 9 of the word: the entity's Invisible states hide it from every viewer, allies and its own client too
// (0xc1db30). D.Va's pilot has it while she rides (0x26A n137, no team).
const concealAllBit = 0x200

// concealBits is what the states that hide the body put into its filter word now.
func (p *Player) concealBits() uint64 {
	var bits uint64
	if len(p.concealers) > 0 {
		bits |= concealBit
	}
	if len(p.concealersAll) > 0 {
		bits |= concealAllBit
	}
	return bits
}

// conceal is a state of the player's body script (key) beginning to hide the body from the entities not on a team or, for
// nodes.ConcealFromAll, from every viewer, or ending (nodes.ConcealWorld). The word can say those two things, so a team that is
// not the body's own is refused (false). When the body starts or stops being hidden, every client that has the body is sent its
// word again.
func (m *Match) conceal(p *Player, team int, key *runtime.State, on bool) bool {
	if on && team != nodes.ConcealFromAll && teamBit<<uint(team) != p.teamBit() {
		m.warnf("a state wants %s's body hidden from all but team %d, which is not its own: nothing is hidden", p.name, team)
		return false
	}
	was := p.concealBits()
	switch {
	case !on:
		delete(p.concealers, key)
		delete(p.concealersAll, key)
	case team == nodes.ConcealFromAll:
		if p.concealersAll == nil {
			p.concealersAll = map[*runtime.State]struct{}{}
		}
		p.concealersAll[key] = struct{}{}
	default:
		if p.concealers == nil {
			p.concealers = map[*runtime.State]struct{}{}
		}
		p.concealers[key] = struct{}{}
	}
	if p.concealBits() == was || !p.hasBody {
		return true
	}
	m.tellOwnWord(p)
	for _, viewer := range m.players {
		// a create on its way carries the word; the owner's own client is told by tellOwnWord
		if viewer != p && viewer.Ready() && viewer.seen.seen[p.body] {
			word := p.bodyWordFor(viewer)
			update := world.NewEntityUpdate(p.body)
			update.Op = world.OpUpdate
			update.Build = func(origin int) (*world.Record, error) {
				return world.Update(origin, world.Components{{Index: 26, Values: []any{word}}})
			}
			viewer.Queue(update)
		}
	}
	return true
}

// bodyWordFor is the player's body word (component 26) as the viewer's client is to hold it now: the team, concealment and kind bits,
// and on the player's own client the spectator bit while a hull made around the body is there (settleOwnHulls). A word sent to the
// owner without it would pair the capsule with the hull again.
func (p *Player) bodyWordFor(viewer *Player) uint64 {
	word := p.teamBits() | p.kindBits()
	if viewer == p && p.ownHullBody != 0 && p.ownHullBody == p.body {
		word |= spectatorBit
	}
	return word
}

// tellOwnWords is tellOwnWord and tellPhased for every player, once a tick: a concealment that changed while the owner's create was on its way.
func (m *Match) tellOwnWords() {
	for _, p := range m.players {
		m.tellOwnWord(p)
		m.tellPhased(p)
	}
}

// tellOwnWord sends the owner's client its own body's word when its concealment bits are not the ones that client holds. Bit 9 hides
// the body from its own client too (the view-list pass 0x7ee5b0 -> 0xc1db30; Echo's Duplicate: live p110 run 3, her old body drawn in
// her own view of the copy while the word went to the others only). The seen record never notes the viewer's own body, so the
// owner's client counts as having it once its create arrived (clientHasBody); until then the create carries the word of its send
// (ownComponents), and an update ahead of it named a component of an entity that client did not have (the stock update reader refuses
// it: D.Va's pilot hidden in her first frame, before her body's create; a dead body's concealment ending after its destroy).
func (m *Match) tellOwnWord(p *Player) {
	bits := p.concealBits()
	if bits == p.ownConcealTold || !p.hasBody || !p.Ready() || !m.clientHasBody(p, p) {
		return
	}
	p.ownConcealTold = bits
	word := p.bodyWordFor(p)
	update := world.NewEntityUpdate(p.body)
	update.Op = world.OpUpdate
	update.Build = func(origin int) (*world.Record, error) {
		return world.Update(origin, world.Components{{Index: 26, Values: []any{word}}})
	}
	p.Queue(update)
}
