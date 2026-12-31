// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/driver"
)

const (
	castReach = 40.0 // metres at most to the target of an ability whose aim state names no range
	castEvery = 500  // ticks between two presses for one slot, no ability's cooldown being shorter; castAgain when the press began none
	castAgain = 62
)

// heroGraphActionMask is the buttons the bot's own AI graphs press (data/bot_heroes.json, "graph"), which the hand-tuned tactics then
// leave alone; 0 while the AI may not play.
func (m *Match) heroGraphActionMask(p *Player) int {
	br := p.bot.brain
	if br == nil || br.failed || !p.bot.skilled() || p.bot.dummy || p.npc() || m.waves != nil || !m.fillerMayFight(p) {
		return 0
	}
	return heroGraphButtons[p.hero.Name]
}

// graphCast presses the ability an aim state of the bot's AI is on for, at the target its fire-control slot holds: the graph turns the
// state on while the ability is ready, its slot's selectors choose whom, and the fire control names the button (Ana's 0x0C5B n92: the
// dart, slot 2, a foe; n55: the grenade, slot 3; n56: Nano Boost, slot 4, an ally). It turns to the target before it presses.
func (m *Match) graphCast(p *Player, br *botBrain, c *commands.Command, mask, tick int) {
	s, mi := p.bot.skill(), m.mindOf(p)
	if s == nil || tick < mi.pressUntil && !mi.pressYields || mi.combo != nil || mi.steer != nil { // a mine thrown in a RIP-Tire's run held the tire still
		return
	}
	if t := mi.cast; t.name != "" && tick >= t.at {
		mi.cast = triedPress{}
		if t.runs >= 0 && !m.tookPress(p, t) {
			mi.castAt[mi.castSlot] = tick + castAgain
		}
	}
	target := br.fireTarget(p.entity)
	for _, g := range br.engine.Engages() {
		button := br.buttons[g.Input]
		if button&mask == 0 || button == commands.Secondary || g.Withheld || tick < mi.castAt[g.Slot] {
			continue
		}
		if button == ultimateButton && (p.bodyScript == nil || ultCharge(p.bodyScript) < p.bodyScript.UltCost()) {
			continue
		}
		if _, script := p.steered(); abilitiesCool(script, button) {
			continue
		}
		at, _ := target(p.entity, g.Slot)
		on := m.bodyOwner(at)
		if on == nil || on.mover == nil {
			continue
		}
		if d := unitDist(p.mover.Position, on.mover.Position); d > min(g.Within, castReach) || d < g.MinRange || !m.sees(p, on) {
			continue
		}
		if mi.castAt == nil {
			mi.castAt = map[int]int{}
		}
		mi.castAt[g.Slot] = tick + castEvery
		mi.cast, mi.castSlot = triedPress{name: buttonNames[button], button: button, at: tick + missedAfter, runs: m.abilityRuns(p, button)}, g.Slot
		m.pressAt(p, mi, c, s, button, on, 0, tick)
		mi.note("graph " + buttonNames[button])
		return
	}
}

func (br *botBrain) graphActionBits(pawn uint32, requests []driver.ButtonPress, mask int) int {
	var bits int
	var singles map[[3]int]bool
	for _, request := range requests {
		if request.Entity != pawn {
			continue
		}
		bit, ok := driver.ButtonBit(request.Button)
		if !ok || bit&mask == 0 {
			continue
		}
		if request.Single {
			if singles == nil {
				singles = map[[3]int]bool{}
			}
			singles[request.Key] = true
			if br.graphPressed[request.Key] {
				continue
			}
		}
		bits |= bit
	}
	br.graphPressed = singles
	return bits
}
