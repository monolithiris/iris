// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import "fmt"

// The hits of players with a client that took no health, a line each with why: what the near-miss lines (noteNearMiss) do not cover, as those are
// of a hitscan shot that met nobody. They change nothing a client gets.

// refusedEvery is the fewest match ticks between two lines of one shooter, target and reason: about 2 s, as a beam strikes every tick.
const refusedEvery = 125

// Reasons more than one path gives.
const (
	refusedPhased = "it is phased out"
	refusedRoom   = "it stands in its spawn room"
)

type refusedHit struct {
	shooter, target uint32
	why             string
}

// noteRefused logs that a strike of a player with a client on another's body, a shot's, a blast's, a melee's or an ability's, took no health.
func (c *Combat) noteRefused(shooter Combatant, t Target, amount float64, why string) {
	if c.cfg.Log == nil || c.cfg.Arena == nil || shooter == nil || amount <= 0 || sideOf(shooter) != "client" || sameShooter(t, shooter) {
		return
	}
	key := refusedHit{shooter.PlayerEntity(), t.Entity, why}
	if at, ok := c.refusedAt[key]; ok && c.tick-at < refusedEvery {
		return
	}
	if c.refusedAt == nil || len(c.refusedAt) > 256 { // the bodies of a long match
		c.refusedAt = map[refusedHit]int{}
	}
	c.refusedAt[key] = c.tick
	c.cfg.Log.Infof("[game] %s: %s's hit of %.1f on %s took no health: %s (match tick %d)", c.cfg.Arena.Label(), shooter.Name(), amount, nameOf(t), why, c.tick)
}

// nameOf is what a log line calls a target.
func nameOf(t Target) string {
	switch {
	case t.Player != nil:
		return t.Player.Name()
	case t.Bot != nil:
		return t.Bot.Name
	}
	return fmt.Sprintf("%08X", t.Entity)
}

// brush is an enemy a projectile passed within nearMissGrow of, over its own radius, and did not meet.
type brush struct {
	name string
	why  string // why it could not meet them, "" when it only passed
	at   Vec
	tick int
}

// noteBrush keeps the first enemy the step of a projectile of a player with a client passes that near within reach without meeting it. pose is the
// body as the step cast at it, gap how far its reach is from the step.
func (c *Combat) noteBrush(r *Rocket, m move, reach float64, t, pose Target, gap, grow float64, why string) {
	if r.brushed != nil || c.cfg.Log == nil || gap > grow+nearMissGrow || sideOf(r.Shooter) != "client" {
		return
	}
	if along, _, ok := pose.TraceGrown(m.from, m.direction, reach, grow+nearMissGrow); ok {
		r.brushed = &brush{nameOf(t), why, Along(m.from, m.direction, along), c.tick}
	}
}

// notePhased notes the phased enemies the step passes that near: the projectile flies through them, so firstHit does not cast at them.
func (c *Combat) notePhased(r *Rocket, m move, reach float64, all []Target, grow float64) {
	if r.brushed != nil || c.cfg.Log == nil || sideOf(r.Shooter) != "client" || r.Direct == nil || !r.Direct.Reach.Enemies || r.Direct.Contact.PassesEnemies {
		return
	}
	end := Along(m.from, m.direction, m.length)
	for _, t := range all {
		if c.vitalsOf(t).Dead() || c.allied(r.Shooter, t) || !c.phasedFrom(r.Shooter, t) {
			continue
		}
		pose := c.shownTo(r, t)
		c.noteBrush(r, m, reach, t, pose, SegmentDistance(pose.Feet, m.from, end)-pose.reach(), grow, refusedPhased)
	}
}

// logBrush logs the enemy a projectile brushed, once it ended on no body; one line per shooter every nearMissEvery ticks.
func (c *Combat) logBrush(r *Rocket, how string) {
	b := r.brushed
	if b == nil || c.cfg.Arena == nil {
		return
	}
	r.brushed = nil
	who := r.Shooter.PlayerEntity()
	if at, ok := c.brushedAt[who]; ok && c.tick-at < nearMissEvery {
		return
	}
	if c.brushedAt == nil {
		c.brushedAt = map[uint32]int{}
	}
	c.brushedAt[who] = c.tick
	grow := 0.0
	if r.Direct != nil {
		if grow = r.Direct.Radius; r.Direct.Reach.Enemies {
			grow = max(grow, r.Direct.ImpactRadius) // as firstHit
		}
	}
	why := ""
	if b.why != "" {
		why = " (" + b.why + ")"
	}
	c.cfg.Log.Infof("[game] %s: %s's projectile (radius %.2f m) passed %s by under %.2f m%s at (%.2f, %.2f, %.2f), match tick %d, and ended: %s",
		c.cfg.Arena.Label(), r.Shooter.Name(), grow, b.name, nearMissGrow, why, b.at[0], b.at[1], b.at[2], b.tick, how)
}
