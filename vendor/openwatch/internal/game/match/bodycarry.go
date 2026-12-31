// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// bodyCarry is what a body held when its statescript failed (keepBody), which the body made again for it (restartBodyScript)
// takes back (applyCarry): the numbers in its entity's variables (the ammunition, the resources, the charges the data keeps
// there), what its active Abilities held (nodes.KeepAbilities: the cooldowns left, the instance variables they name), its pools
// and its ultimate's charge. Its place, facing and life are kept by the rebuild itself (switchHero in place, a living body only).
// It is for the same body definition only: a hero change in between drops it.
type bodyCarry struct {
	body      uint64
	vars      map[int]expr.Value
	abilities []nodes.AbilityKeep
	pools     [3]float64
	hasPools  bool
	ult       float64
	held      float64 // D.Va's kept mech charge (heldShare), given back by the rebuilt body's start
	until     int     // the tick after which what is not yet back is dropped (an Ability that did not come again)
	varsDone  bool    // the entity's variables went back (at the new script's first command, after its own start)
	poolsDone bool
}

// carryTicks is how long a rebuilt body waits for its Abilities to come again (about 2 s): they begin with their graphs, some
// a few frames after the script's start. A server's bound, not a rule of the game.
const carryTicks = 125

// keepBody takes what the player's failing body holds, before its script stops.
func (m *Match) keepBody(p *Player) {
	script := p.bodyScript
	if script == nil || !p.hasBody {
		return
	}
	c := &bodyCarry{body: p.ownBodyGUID(), vars: map[int]expr.Value{}, ult: ultCharge(script), held: m.heldShare(p)}
	func() {
		defer func() { _ = recover() }() // a component the panic left half-written: what was read so far is kept
		for _, v := range script.Comp.EntityVars() {
			if value := v.Value(); nodes.IsPlainNumber(value) {
				c.vars[v.ID] = value
			}
		}
		c.abilities = nodes.KeepAbilities(script.Comp)
	}()
	if now, _, ok := m.combat.PoolsOf(p.body); ok {
		c.pools, c.hasPools = now, true
	}
	p.scriptCarry = c
}

// applyCarry gives the rebuilt body what the failed one held, as far as its new script has it now: run after each of the new
// script's commands until everything is back or the carry's time is over. The writes are the server's to its own body's
// variables, which the next owner frame carries to the client as changes.
func (m *Match) applyCarry(p *Player) {
	c := p.scriptCarry
	if c == nil || p.bodyScript == nil {
		return
	}
	if c.body != p.ownBodyGUID() || m.tick > c.until && c.until != 0 {
		p.scriptCarry = nil
		return
	}
	comp := p.bodyScript.Comp
	if !c.varsDone {
		c.varsDone = true
		for id, value := range c.vars {
			if id == 342 {
				continue // the ultimate's charge came with the body's start (keepUltimate)
			}
			if v := comp.EntityVar(id, false); v != nil && nodes.IsPlainNumber(v.Value()) && v.Value() != value {
				comp.Set(id, value)
			}
		}
	}
	if !c.poolsDone && c.hasPools {
		if _, _, ok := m.combat.PoolsOf(p.body); ok {
			c.poolsDone = true
			m.combat.LowerPoolsTo(p.body, c.pools)
		}
	}
	left := c.abilities[:0]
	for _, k := range c.abilities {
		if !k.Restore(comp) {
			left = append(left, k)
		}
	}
	c.abilities = left
	if len(c.abilities) == 0 && (c.poolsDone || !c.hasPools) {
		p.scriptCarry = nil
		m.logf("%s's rebuilt body has what the failed one held back", p.name)
	}
}
