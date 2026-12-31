// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"openwatch/internal/game/messages"
	"openwatch/internal/game/onfire"
	"openwatch/internal/game/stats"
	"openwatch/internal/jamcodec"
)

// The On Fire system's door for everything that happens in a match: combat itself (eliminations, assists, healing) by
// the stat events of the game's table (onfire.Table), and the graphs' scored events by their own points (Score).

// Award puts what stat events earned on the player's On Fire score and returns the points gained (0: none, or fire is
// off). The elimination and assist notices carry them.
func (c *Combat) Award(p Combatant, earned ...onfire.Earned) int {
	if c.cfg.Fire == nil || p == nil || p.Fire() == nil {
		return 0
	}
	total := c.cfg.Fire.Award(p.Fire(), earned...)
	var group onfire.Toast
	var points float32
	for _, e := range earned {
		switch e.Event {
		case onfire.Elimination, onfire.KillShare, onfire.OffensiveAssist, onfire.Assist:
			continue // 25005 carries the kill or assist and its points.
		}
		toast := c.cfg.Fire.Table.EventToast(e.Event)
		if toast.Text == 0 {
			continue
		}
		if group.Text != toast.Text {
			c.fireToast(p, group, points)
			group, points = toast, 0
		}
		points += float32(e.Amount) * c.cfg.Fire.Table.Weight(p.Fire().Hero(), e.Event)
	}
	c.fireToast(p, group, points)
	return total
}

// petKill is what destroying an enemy's pet earns the destroyer: the table's Pet Elimination, 1, and their share of the
// damage the pet took (onfire.PetElimination, onfire.PetKillShare). A pet's last hit is paid once: a pet with no health
// left takes no more damage (petShot is not reached on none dealt).
func petKill(v *Vitals, by Combatant) []onfire.Earned {
	return []onfire.Earned{{Event: onfire.PetElimination, Amount: 1}, {Event: onfire.PetKillShare, Amount: v.share(by)}}
}

type namedPetEliminations interface {
	NamedPetElimination(entity uint32) bool
}

// awardPetKill sends the entity that 1FC0 n12 uses to format a named pet elimination.
func (c *Combat) awardPetKill(shooter Combatant, entity uint32, v *Vitals) {
	earned := petKill(v, shooter)
	if pets, ok := c.cfg.Arena.(namedPetEliminations); ok && pets.NamedPetElimination(entity) {
		c.notice(shooter, entity, false, c.cfg.Fire.Award(shooter.Fire(), earned...))
		return
	}
	c.Award(shooter, earned...)
}

// Score puts a graph's scored event's points (STUStatescriptActionGainedScore) on the player's On Fire score and returns those gained.
func (c *Combat) Score(p Combatant, action uint64, points float64) int {
	if c.cfg.Fire == nil || p == nil || p.Fire() == nil {
		return 0
	}
	gained := onfire.Gained(p.Fire(), float32(points))
	c.fireToast(p, c.cfg.Fire.Table.ActionToast(action), float32(points))
	return gained
}

func (c *Combat) fireToast(p Combatant, group onfire.Toast, points float32) {
	if show := p.Fire().AddToast(group, points, c.now); show != 0 {
		queueFireToast(p, group.Text, show)
	}
}

func queueFireToast(p Combatant, text uint64, points uint16) {
	p.QueueReliable(messages.PopupMessageID, jamcodec.Message{"+0x78": points, "+0x80": text})
}

// fireUpdate lets dt seconds pass for every player's fire (Update leaves the first tick out: its step is the whole time
// since the start).
func (c *Combat) fireUpdate(dt float64) {
	if c.cfg.Fire == nil || !(dt > 0) {
		return
	}
	for _, p := range c.cfg.Arena.Combatants() {
		if f := p.Fire(); f != nil {
			if f.OnFire() { // Time Spent on Fire (event 40): the step's seconds while it was on fire
				p.Stats().Event(stats.EventOnFire, dt)
			}
			f.Update(dt)
			f.FlushToasts(c.now, func(text uint64, points uint16) {
				queueFireToast(p, text, points)
			})
		}
	}
}
