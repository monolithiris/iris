// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"slices"

	"openwatch/internal/game/script/expr"
)

// CreditWindow is how many seconds before a death a player's damage still earns them an elimination credit. The real game's
// window and any damage threshold are server engine logic that the client data does not have: this is a guess to be tuned.
const CreditWindow = 5.0

// Attack is damage a player did to a body: the player, when, how much, and the tags of the hit.
type Attack struct {
	By     Combatant
	At     float64
	Amount float64
	Tags   []uint64
}

// recordHeal notes healing a player gave this body, for the defensive assists, and drops what is out of the window.
func (v *Vitals) recordHeal(by Combatant, now, amount float64) {
	v.heals = slices.DeleteFunc(v.heals, func(a Attack) bool { return now-a.At > CreditWindow })
	v.heals = append(v.heals, Attack{By: by, At: now, Amount: amount})
}

// recordAttack notes damage a player did to this body with a hit of these tags, for the elimination credits, and drops what
// is out of the window.
func (v *Vitals) recordAttack(by Combatant, now, amount float64, tags []uint64) {
	v.attacks = slices.DeleteFunc(v.attacks, func(a Attack) bool { return now-a.At > CreditWindow })
	v.attacks = append(v.attacks, Attack{By: by, At: now, Amount: amount, Tags: tags})
}

// creditTags are the tags of the last hit a credited player's damage on this body had, which its elimination credit carries
// as 0x3D (eliminatedParams). INFERRED: the last hit's, not every hit's; the client's listeners (0x0043 n5 copies 0x3D
// into #510 and tests it for the melee tag 0x302) read one list, and which of a contributor's hits fills it is not read.
func (v *Vitals) creditTags(p Combatant) []uint64 {
	for i := len(v.attacks) - 1; i >= 0; i-- {
		if a := v.attacks[i]; a.By.Slot() == p.Slot() && a.Amount > 0 {
			return a.Tags
		}
	}
	return nil
}

// RecentDamage totals damage received from the supplied attackers during a
// caller's window, independently of the longer elimination credit window.
func (v *Vitals) RecentDamage(now, seconds float64, includes func(Combatant) bool) float64 {
	if v == nil {
		return 0
	}
	total := 0.0
	for _, hit := range v.attacks {
		if now-hit.At < seconds && includes(hit.By) {
			total += hit.Amount
		}
	}
	return total
}

// Who gets credit for a death:
//
// - the killer: the elimination and the final blow (countKill);
// - everyone else who damaged the victim within CreditWindow: an elimination too, with the ELIMINATED notice, but no
// final blow (credited);
// - an assist is help that is not damage: a hack or a discord on the victim, a boost on the killer, healing the killer.
// The engine's own two kinds (assistKinds): an offensive assist is a graph's effect link (STUStatescriptStateAssist,
// Combat.EffectLink) still live on the victim or the killer and credited to an ally of the killer; a defensive assist is
// healing given to the killer within CreditWindow. A hero may add a way of its own (assistRule). An assist gets the
// ASSIST notice and is named in the death message's assist list, which the kill feed shows.

// credited are the players other than the killer and the victim (nil: a bot) whose damage earned them an elimination.
func (c *Combat) credited(v *Vitals, killer, victim Combatant) []Combatant {
	var out []Combatant
	seen := map[int]bool{killer.Slot(): true}
	if victim != nil {
		seen[victim.Slot()] = true
	}
	for _, a := range v.attacks {
		if c.now-a.At > CreditWindow || a.Amount <= 0 || seen[a.By.Slot()] || a.By.Gone() {
			continue
		}
		seen[a.By.Slot()] = true
		out = append(out, a.By)
	}
	return out
}

// An assistRule names the players who get an assist for the death of a body at a time: one rule for one way of helping.
type assistRule struct {
	name string
	who  func(c *Combat, v *Vitals, now float64) []Combatant
}

var assistRules []assistRule

// AddAssistRule registers a way of assisting; a hero whose ability helps a kill without damage calls it when it is set up.
func AddAssistRule(name string, who func(c *Combat, v *Vitals, now float64) []Combatant) {
	assistRules = append(assistRules, assistRule{name, who})
}

// ClearAssistRules drops every registered rule (for tests).
func ClearAssistRules() { assistRules = nil }

// An assist is offensive (stat event 47) or defensive (48). INFERRED from the counters' names and the engine's two inputs
// the server keeps (the effect links, the healing): help that works on the fight (a hack, a discord, a boost) is
// offensive, help that keeps the killer alive is defensive. No retail record tells the line between them; refuted by a
// board where a heal on the killer counts as an offensive assist.
type assistKind int

const (
	offensiveAssist assistKind = iota
	defensiveAssist
)

// assistKinds are the players who assisted a death, each once and with one kind (offensive first), without the killer, the
// victim (nil: a bot, whose body is v.Entity) and the players who already got the elimination credit, and only players still
// in the match: the hero rules (assistRule, offensive), the effect links on the victim or the killer whose credit is an ally
// of the killer (offensive), and the healing given to the killer within CreditWindow (defensive).
func (c *Combat) assistKinds(v *Vitals, killer, victim Combatant, credited []Combatant) ([]Combatant, []assistKind) {
	var out []Combatant
	var kinds []assistKind
	seen := map[int]bool{killer.Slot(): true}
	if victim != nil {
		seen[victim.Slot()] = true
	}
	for _, p := range credited {
		seen[p.Slot()] = true
	}
	add := func(p Combatant, kind assistKind) {
		if p == nil || seen[p.Slot()] || p.Gone() || p.Team() != killer.Team() {
			return
		}
		seen[p.Slot()] = true
		out, kinds = append(out, p), append(kinds, kind)
	}
	for _, p := range c.assisters(v, killer, victim, credited) {
		add(p, offensiveAssist)
	}
	for _, at := range []uint32{v.Entity, killer.Body()} {
		if at == 0 {
			continue
		}
		for _, l := range c.LinksOn(at) {
			if p, ok := c.creditOf(l.Credit); ok {
				add(p, offensiveAssist)
			}
		}
	}
	if kv := c.vitals[killer.Body()]; kv != nil {
		for _, h := range kv.heals {
			if c.now-h.At <= CreditWindow && h.Amount > 0 {
				add(h.By, defensiveAssist)
			}
		}
	}
	return out, kinds
}

// assisters are the players an assist rule names, once each, without the killer, the victim (nil: a bot) and the players who
// already got the elimination credit, and only players still in the match.
func (c *Combat) assisters(v *Vitals, killer, victim Combatant, credited []Combatant) []Combatant {
	var out []Combatant
	seen := map[int]bool{killer.Slot(): true}
	if victim != nil {
		seen[victim.Slot()] = true
	}
	for _, p := range credited {
		seen[p.Slot()] = true
	}
	for _, rule := range assistRules {
		for _, p := range rule.who(c, v, c.now) {
			if seen[p.Slot()] || p.Gone() {
				continue
			}
			seen[p.Slot()] = true
			out = append(out, p)
		}
	}
	return out
}

// assistEntities are the assisters' bodies as the death message's assist list has them.
func assistEntities(assisters []Combatant) expr.Array {
	out := expr.Array{}
	for _, p := range assisters {
		if body := p.Body(); body != 0 {
			out = append(out, expr.Entity{ID: body})
		}
	}
	return out
}

// share is the part of the body's whole health (all pools) the player's damage took in the window, at most 1: the
// amount of the elimination's On Fire event onfire.KillShare.
func (v *Vitals) share(by Combatant) float64 {
	if by == nil || v.MostTotal() <= 0 {
		return 0
	}
	sum := 0.0
	for _, a := range v.attacks {
		if a.By.Slot() == by.Slot() {
			sum += a.Amount
		}
	}
	return min(sum/v.MostTotal(), 1)
}
