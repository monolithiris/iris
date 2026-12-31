// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// gateMessage is the message the mode holds now: none while the heroes are assembled, the nearest the server comes to
// the live game's setup, when the ultimate does not charge.
//
// A game mode holds a message on the players' bodies while one of its states is on: guidname.MessagePlaying (0x694) while
// the match plays (the Practice Range from its start, 13C0 st3; the PvP modes in their play, 0F4A st18),
// guidname.MessageWaiting (0x700) while it waits for players (0F4A st5). Graph 0x1C7 holds #2426e up under either (n75, n76;
// its other way, n78, is for STUConfigVarIsGameModeLegacy, which the server answers false), and the ultimate charges only
// under #2426e (0x0B8B: by itself, from damage and from healing).
func (m *Match) gateMessage() (uint64, bool) {
	switch {
	case m.controller.IsPractice() || m.playing():
		return guidname.MessagePlaying, true
	case m.WaitingForPlayers():
		return guidname.MessageWaiting, true
	case m.settingUp():
		return guidname.MessageSetup, true
	case m.assembling():
		return guidname.MessageAssemble, true
	}
	return 0, false
}

// holdGate holds the phase message for scripts without a mode signal subscription.
// Drop the old message first because the playing and waiting receivers share a stack in 0x1C7.
func (m *Match) holdGate(script *driver.BodyScript) {
	if m.hearsMode(script) {
		return
	}
	want, ok := m.gateMessage()
	for _, message := range [...]uint64{guidname.MessagePlaying, guidname.MessageWaiting, guidname.MessageAssemble, guidname.MessageSetup} {
		if !ok || message != want {
			script.Comp.DropHeld(message)
		}
	}
	if ok {
		script.Comp.HoldMessage(runtime.Delivery{Message: want})
	}
}

// hearsMode reports whether the mode's graph runs and its signals are held on this script.
func (m *Match) hearsMode(script *driver.BodyScript) bool {
	return m.modeRuns() && slices.Contains(m.modePlay.scripts, script)
}

// gate holds the mode's message of the moment on a statescript the match started, and keeps the script for the phase's
// changes (holdGates).
func (m *Match) gate(script *driver.BodyScript) {
	m.gated = append(slices.DeleteFunc(m.gated, (*driver.BodyScript).Retired), script)
	m.holdGate(script)
}

// holdGates holds the mode's message of the moment on every statescript the match wired that still runs: after the
// match's phase changed.
func (m *Match) holdGates() {
	m.gated = slices.DeleteFunc(m.gated, (*driver.BodyScript).Retired)
	for _, script := range m.gated {
		m.holdGate(script)
	}
}

// ultKept is the ultimate charge a body leaves to the next body of the same hero: a respawn keeps it, a new hero does
// not (the wiki's Ultimate Meter: "Switching hero will reset the Ultimate Meter to 0%, but deaths will not").
type ultKept struct {
	body   uint64  // the body definition it was charged on
	charge float64 // its own
	held   float64 // the share of a mech's cost it kept for the next mech (heldShare)
}

// keepUltimate notes the charge of a body that is about to be replaced: the next one has it if it is of the same hero, and
// it is dropped for
// another hero.
func (m *Match) keepUltimate(p *Player, hero uint64) {
	p.ultKept = ultKept{}
	if c := p.scriptCarry; p.bodyScript == nil && c != nil && hero == p.hero.GUID {
		p.ultKept = ultKept{body: c.body, charge: c.ult, held: c.held} // a body made again for a fault (bodycarry.go)
		return
	}
	if p.bodyScript == nil || hero != p.hero.GUID {
		return
	}
	p.ultKept = ultKept{body: p.ownBodyGUID(), charge: ultCharge(p.bodyScript), held: m.heldShare(p)}
}

// heldShare is the mech charge D.Va's pilot keeps, as a share of the mech's cost (#2511e of #7351e, set when her mech lets her
// go, 0x026A n147, n148): the driven mech's own if she dies in it (a kill volume takes both at once). Retail keeps it through a
// death on her pilot (n132 still adds to it while she is dead); here a respawn makes a new pilot, so it is handed over. Only
// her own pilot holds #2511e: Echo's body driving a copy gets 0, as a clone keeps none (0x0B49 n23, n25 on #28985e).
func (m *Match) heldShare(p *Player) float64 {
	if p.bodyScript == nil {
		return 0
	}
	chargeVar, costVar := m.deps.Names.UltHeld()
	charge, cost := p.bodyScript.Comp.EntityVar(chargeVar, false), p.bodyScript.Comp.EntityVar(costVar, false)
	if charge == nil || cost == nil {
		return 0
	}
	if d := p.driven(); d != nil && d.script != nil {
		if mech := d.script.UltCost(); mech > 0 {
			return min(ultCharge(d.script)/mech, 1)
		}
	}
	if !(expr.Float(cost.Value()) > 0) {
		return 0
	}
	return min(expr.Float(charge.Value())/expr.Float(cost.Value()), 1)
}

// takeUltimate is what a new body starts with: what the player's last body of the same definition kept, once.
func (p *Player) takeUltimate() ultKept {
	kept := p.ultKept
	p.ultKept = ultKept{}
	if kept.body != p.ownBodyGUID() {
		return ultKept{}
	}
	return kept
}

// giveHeld sends a new body its kept mech charge with the game's own set-charge message: the pilot stores it and passes it on
// once her mech is there (0x0B49 n28 to n30). A direct write would not last, as her first frame copies the charge of a mech she
// has not called yet (0x026A n147). The controller graph's sender of it (0x0C90 n274) is for a hero change and waits on the
// master's #32271, which no graph writes and this server does not set, so it stays silent and this is the respawn's only
// sender.
func (m *Match) giveHeld(script *driver.BodyScript, share float64) {
	if share > 0 {
		message, param := m.deps.Names.UltSet()
		script.Comp.SendMessage(message, &runtime.Params{ByID: map[int]expr.Value{param: expr.F32(share)}}, script.Comp.Entity)
	}
}

// markFreshRound clears the charge at the next spawn. The mode can address the player or its primary body, including a copy.
func (m *Match) markFreshRound(target uint32) {
	for _, p := range m.players {
		if !p.gone && (p.entity == target || p.hasBody && (p.body == target || m.pawnOf(p) == target)) {
			p.freshRound = true
		}
	}
}

// noteUltimates writes a line when a player's body spends its charged ultimate (#342 leaves the cost), with the living enemies
// it meets: what the ultimate's statescript weighs each tick (Deadeye marks every enemy it sees), so a slow tick after it is
// read against the line's time. The line holds no wall-clock figure: the match's lines are the same each run of a test.
func (m *Match) noteUltimates() {
	for _, p := range m.players {
		script := p.bodyScript
		if script == nil || !p.hasBody || m.combat.IsDead(p) || script.UltCost() <= 0 {
			p.ultReady = false
			continue
		}
		ready := ultCharge(script) >= script.UltCost()
		if p.ultReady && !ready {
			m.logf("%s casts the ultimate (%s): %d living enemies", p.name, p.hero.Name, m.livingEnemies(p))
		}
		p.ultReady = ready
	}
}

// livingEnemies counts the bodies of the other teams that are alive: players, hero bots and a mission's units.
func (m *Match) livingEnemies(p *Player) int {
	n := 0
	for _, o := range m.players {
		if o.team != p.team && !o.gone && o.hasBody && !o.spectator() && !m.combat.IsDead(o) {
			n++
		}
	}
	return n
}
