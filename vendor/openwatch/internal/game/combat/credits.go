// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"slices"

	"openwatch/internal/game/script/nodes"
)

// The engine's book of who did what to whom, which the graphs' push credits and effect links fill (nodes/credits.go). After
// commit c6a7e5c6 (combat/pushes.go, links.go).

// maxLinks is how many effect links the combat keeps (the oldest ended ones go first).
const maxLinks = 1024

// pushed is the last push of a victim and when it was.
type pushed struct {
	nodes.PushRecord
	at float64
}

// Link is an effect link as the combat keeps it: when it began and, once its state ended, when. Nothing in the combat reads it
// by itself (HYPOTHESIS, gap-graph-damage, of its meaning: nodes.EffectLink), so the match's outcome does not change.
type Link struct {
	nodes.EffectLink
	Begun float64
	// Ended is when the state ended; Open is true while it is on.
	Ended float64
	Open  bool
}

// Live says the link holds at a time: its state is on, or ended less than its Seconds ago.
func (l Link) Live(now float64) bool { return l.Open || now-l.Ended <= l.Seconds }

// RecordPush keeps a push as its victim's last. A body that pushes itself is no credit. A push that names no ability keeps
// the one the same pusher's last push named (glorp-doom's Match.pushed: the knockback graph 00F8 names it in its
// STUStatescriptActionAddCGLogicCombatEvent alone, not in its STUStatescriptActionSetKnockerback).
func (c *Combat) RecordPush(p nodes.PushRecord) {
	p.Victim, p.Instigator = c.pushBody(p.Victim), c.pushBody(p.Instigator)
	if p.Victim == 0 || p.Instigator == 0 || p.Victim == p.Instigator {
		return
	}
	if c.pushes == nil {
		c.pushes = map[uint32]pushed{}
	}
	next := pushed{PushRecord: p, at: c.now}
	if was, ok := c.pushes[p.Victim]; ok && was.Instigator == p.Instigator {
		if p.Loadout == 0 {
			next.Loadout = was.Loadout
		}
	}
	c.pushes[p.Victim] = next
}

// pushBody is the body of the player whose own entity is entity, else entity: a push names its pusher as a graph has it, and
// the hook's victim graph 01C9 names the controller (n50, n51: m_knockerback GetEntityController of the sender), which the
// credit (pushCredit, a body's entity) and the landing's knock check (Match.knocking) would not find. MEASURED 2026-12-02
// (match bench, Roadhog's hook): its push named A0000100, Roadhog's player, and ended when the pulled body landed.
func (c *Combat) pushBody(entity uint32) uint32 {
	if entity == 0 || c.cfg.Arena == nil {
		return entity
	}
	for _, p := range c.cfg.Arena.Combatants() {
		if p.HasBody() && p.PlayerEntity() == entity {
			return p.Body()
		}
	}
	return entity
}

// PushOf is a victim's last push and when it was given; false for none.
func (c *Combat) PushOf(victim uint32) (nodes.PushRecord, float64, bool) {
	p, ok := c.pushes[victim]
	return p.PushRecord, p.at, ok
}

// EndPush drops a victim's push: a death after it is the victim's own (the match ends it at a landing or a jump of the
// body's own, Match.stepPushes).
func (c *Combat) EndPush(victim uint32) { delete(c.pushes, victim) }

// pushCredit is the combatant a death a victim takes from the world (a kill volume, a fall) is credited to: the enemy whose
// push it was given last, within the push window (expr.Names.PushWindow, the client-constants entry combat.push_window, UNKNOWN:
// a guess of 5 s; no client code decides it); nil when nobody pushed it, the death is its own.
// The ability is the push's (its m_loadout), the kill feed's icon of the death (param 0x03E6), 0 when it named none, and the
// tags are the knock's package's, the fall's killing blow's.
func (c *Combat) pushCredit(victim Target) (Combatant, Package) {
	p, ok := c.pushes[victim.Entity]
	if !ok || c.cfg.Names == nil || c.now-p.at > c.cfg.Names.PushWindow() {
		return nil, Package{}
	}
	for t := range c.eachTarget() {
		if t.Entity == p.Instigator && t.Player != nil && t.Team != victim.Team {
			return t.Player, Package{Loadout: p.Loadout, Tags: p.Tags}
		}
	}
	return nil, Package{}
}

// EffectLink keeps a link that begins and closes one whose state ends.
func (c *Combat) EffectLink(link nodes.EffectLink, on bool) {
	if on {
		if len(c.links) >= maxLinks {
			if at := slices.IndexFunc(c.links, func(l Link) bool { return !l.Open }); at >= 0 {
				c.links = slices.Delete(c.links, at, at+1)
			} else {
				c.links = c.links[1:]
			}
		}
		c.links = append(c.links, Link{EffectLink: link, Begun: c.now, Open: true})
		return
	}
	for i := range c.links {
		if l := &c.links[i]; l.Open && l.Key == link.Key && l.Target == link.Target {
			l.Open, l.Ended = false, c.now
			return
		}
	}
}

// LinksOn are the links that hold now on a target.
func (c *Combat) LinksOn(target uint32) []Link {
	var out []Link
	for _, l := range c.links {
		if l.Target == target && l.Live(c.now) {
			out = append(out, l)
		}
	}
	return out
}
