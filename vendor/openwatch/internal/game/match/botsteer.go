// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/commands"
)

// steering is what a filler does with the body or the pet an ultimate gives it to steer (Meteor Strike's aim, the RIP-Tire): it goes
// at the nearest enemy and presses a button there. The numbers are data (bot_heroes.json, "steer").
type steering struct {
	press  int
	within float64 // metres on the ground
	most   int     // ticks it lasts at most
}

const pressGap = 5 // ticks between two presses of a button that is tapped again and again

func (m *Match) startSteer(p *Player, mi *botMind, s *steering, tick int) {
	if mi.steer = s; s == nil {
		return
	}
	mi.steerScript, mi.steerDrive = p.bodyScript, nil
	mi.steerButton, mi.steerRuns, mi.steerUntil = mi.tried.button, mi.tried.runs, tick+missedAfter
}

// steer takes the command of a filler that steers; what it would do else is dropped until the ability ends.
// A pet on the ground (the RIP-Tire) takes the way a bot of its own would walk, round the walls; Meteor Strike's aim goes straight.
func (m *Match) steer(p *Player, c *commands.Command, tick int) {
	mi := p.bot.mind
	if mi == nil || mi.steer == nil {
		return
	}
	if p.bodyScript != mi.steerScript { // a new body: the old one's ability never ends
		mi.steer = nil
		return
	}
	runs, running := abilitiesOn(mi.steerScript, mi.steerButton)
	began := runs != mi.steerRuns
	if began && mi.steerRuns >= 0 {
		mi.steerRuns, mi.steerUntil = -1, tick+mi.steer.most
	}
	if tick >= mi.steerUntil || !p.hasBody || m.combat.IsDead(p) || mi.steerRuns < 0 && !running && p.driven() == nil {
		mi.steer = nil
		return
	}
	if mi.steerRuns >= 0 || tick < mi.pressUntil {
		return // not begun, or its press still held
	}
	mv, _ := p.steered()
	near := math.Inf(1)
	var goal [3]float64
	for _, e := range m.players {
		if !p.hostileTo(e) || !e.hasBody || e.mover == nil || m.combat.IsDead(e) {
			continue
		}
		em, _ := e.steered()
		if d := flat(mv.Position, em.Position); d < near {
			near, goal = d, em.Position
		}
	}
	c.Buttons, c.Forward, c.Right = 0, 0, 0
	if math.IsInf(near, 1) {
		return
	}
	to, over := goal, true
	pet := p.driven() != nil
	if pet {
		if mi.steerDrive == nil {
			mi.steerDrive = &botDrive{}
		}
		to, over = mi.steerDrive.toward(m, mv.Position, goal, tick), sameFloor(mv.Position, goal)
	}
	c.Yaw, c.Pitch, c.Forward = wayYaw(to[0]-mv.Position[0], to[2]-mv.Position[2]), 0, 127
	if pet {
		m.hop(mi.steerDrive, c, mv.Position, to, tick)
	}
	if over && near <= mi.steer.within && tick%(tacticTap+pressGap) < tacticTap {
		c.Buttons = mi.steer.press
	}
}

// pressesAgain is whether an ultimate's button is down this tick: it is let go and pressed again until the ability begins, since a press
// while another ability runs, or a shot, is lost. Nothing else is pressed meanwhile.
func (m *Match) pressesAgain(p *Player, mi *botMind, c *commands.Command) bool {
	c.Buttons = 0
	at := (m.tick - mi.pressAgain) % (mi.pressHold + pressGap)
	if at == 0 && m.tick != mi.pressAgain && m.abilityRuns(p, mi.tried.button) != mi.tried.runs {
		mi.pressAgain, mi.pressUntil = 0, m.tick
		return false
	}
	return at < mi.pressHold
}
