// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "openwatch/internal/game/world"

const deathKillCamExitTicks = 1000 / 16

type deathKillCamExit struct {
	stop, possession, destroy      *world.EntityUpdate
	command, arrivedCommand, until int
	received                       bool
}

func (e *deathKillCamExit) Arrived(int) { e.received = true }

func (m *Match) beginDeathKillCamExit(p *Player) {
	if p.killCamExit != nil {
		return
	}
	stop, command, err := p.bodyScript.EndDeathReel(m.newestFrame(p))
	if err != nil {
		m.warnf("%s's death replay cannot stop: %v", p.name, err)
		return
	}
	if stop == nil {
		return
	}
	e := &deathKillCamExit{stop: stop, command: command, until: m.tick + deathKillCamExitTicks}
	p.killCamExit = e
	stop.Stream = e
	p.out.QueueEntities([]*world.EntityUpdate{stop})
}

func (p *Player) finishDeathKillCamExit(command int) {
	e := p.killCamExit
	if e == nil {
		return
	}
	if p.m.tick < e.until {
		if !e.received || command <= e.command {
			return
		}
		// The receipt can ride with a command made before the stop applied.
		if e.arrivedCommand == 0 {
			e.arrivedCommand = command
			return
		}
		if command <= e.arrivedCommand {
			return
		}
	}
	p.clearDeathKillCamExit()
	var updates []*world.EntityUpdate
	if e.possession != nil {
		updates = append(updates, e.possession)
	}
	if e.destroy != nil {
		updates = append(updates, e.destroy)
	}
	p.out.QueueEntities(updates)
}

func (p *Player) clearDeathKillCamExit() {
	if e := p.killCamExit; e != nil {
		e.stop.Resend = false
		p.killCamExit = nil
	}
}
