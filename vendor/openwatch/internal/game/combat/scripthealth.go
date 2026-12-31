// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"

	"openwatch/internal/game/world"
)

// SetHealthTo is Set Player Health's STUStatescriptActionSetHealth (0x2A32 n2, nodes.HealthSetter through the mode's world): an
// entity's pools together set to an amount (Vitals.SetTotal), "without affecting stats or granting damage/healing credit" and
// "only ... on living players" (the action's text). The graph's amount is at least 1 (its STUConfigVarGetCGLogicValue's
// m_minValue); kept so here, a set to nothing would leave a body without health that never died. The entity is resolved as
// HealEntity resolves it and its own statescript is told. False: the entity is no living combatant.
func (c *Combat) SetHealthTo(entity uint32, amount float64) bool {
	subject, ok := c.Resolve(entity)
	if !ok || subject.Vitals.Dead() {
		return false
	}
	subject.Vitals.SetTotal(max(amount, 1))
	if subject.Tell != nil {
		subject.Tell()
	}
	return true
}

// SetTotal puts the pools together at amount, crediting no one: a raise fills them as Heal does (health, armour, then shields,
// each to its maximum, temporary parts not), a lowering takes them as Damage does (shields, armour, then health) with no
// armour block. HYPOTHESIS: the orders are Heal's and Damage's; the action is server-only, no client code to read.
func (v *Vitals) SetTotal(amount float64) {
	d := amount - v.Total()
	if d > 0 {
		for _, kind := range [...]int{world.HealthPool, world.ArmourPool, world.ShieldsPool} {
			if give := math.Min(d, v.room(kind)); give > 0 {
				v.fill(kind, give)
				d -= give
			}
		}
		return
	}
	for _, kind := range kinds {
		if take := math.Min(-d, v.Now[kind]); take > 0 {
			v.spend(kind, take)
			d += take
		}
	}
}

// ScriptHealth is the health a graph that is no combatant's gives an entity or takes from it (from main, combat/heal.go: a mode's
// graph, the tutorial hurts its player for the Biotic Field lesson, 0xB58 n1272): a positive amount heals as a health pack does
// (HealEntity), a negative one is damage no one dealt (no hit marker, no credit, the target's modifiers not applied). It reports
// whether the entity is a player's body or a made body with its own health. The damage passes StateInvincible and
// StateUnkillable, as before the holds were kept on ScriptHealthFrom: a map object's ModifyHealth (its only caller in play,
// objectHost.Heal) does not hand on its m_evenIfInvincible, and keeping to the holds there refused the kill of a Storm Rising
// unit under its spawn's StateInvincible (TestAStormRisingSpecialsDeathFindsItsMadeControllerOnTheClient).
func (c *Combat) ScriptHealth(entity uint32, amount float64) bool {
	return c.scriptHealth(entity, nil, amount, false, true)
}

// ScriptHealthFrom is ScriptHealth of a graph that names who heals or hurts (a ModifyHealth's m_instigator: the Workshop's
// Heal 0x137C and Damage 0x1483 take it from their healer / damager parameter): the change is told as a heal or a hit
// (Config.Healed / Damaged) with that player, none for no player, and a death it deals is that player's kill. Untold, the
// Workshop's Heal fired no Player Received Healing and its Damage no Player Took Damage, and its kills were the victims'
// own (live 2026-11-10, the workshop test's events). lethal is the package's m_evenIfInvincible (the Workshop's Kill sets it).
func (c *Combat) ScriptHealthFrom(entity, instigator uint32, amount float64, lethal bool) bool {
	var by Combatant
	if instigator != 0 {
		by, _ = c.creditOf(instigator)
	}
	return c.scriptHealth(entity, by, amount, true, lethal)
}

// scriptHealth gives or takes the health. Damage keeps to the holds as damage does: a StateInvincible refuses it and a
// PhaseOut refuses another's (phasedFrom), a StateUnkillable keeps the health at its floor and the body alive, unless the
// package is lethal (m_evenIfInvincible). Without them the Workshop's Damage hurt and killed a player under Set Status
// Invincible or Unkillable ("The Player does not take damage", "health will not drop below 1": 0DE...C46A, C46B).
func (c *Combat) scriptHealth(entity uint32, by Combatant, amount float64, tell, lethal bool) bool {
	for t := range c.eachTarget() {
		if t.Entity != entity || (t.Player == nil && !t.Pet) {
			continue
		}
		if amount >= 0 {
			if given := c.HealEntity(entity, amount); given > 0 && tell && c.cfg.Healed != nil {
				c.cfg.Healed(by, t, given)
			}
			return true
		}
		v := c.vitalsOf(t)
		if v.Dead() || c.spared(t) || (c.cfg.NoDamage != nil && c.cfg.NoDamage()) {
			return true
		}
		if !lethal && (c.refuses(Package{}, entity) || c.phasedFrom(by, t)) {
			return true
		}
		if lowest, _, kept := c.unkillableFloor(entity, v.MostTotal()); kept && !lethal {
			amount = -max(0, min(-amount, v.Total()-lowest))
		}
		dealt := v.Damage(-amount)
		if dealt <= 0 {
			return true
		}
		if t.Pet {
			// The match processes a made body's death from its own pools.
			// Publish those pools without attributing the damage to its owner.
			c.tellPet(t.PetScript, entity)()
			return true
		}
		victim := t.Player
		if tell && c.cfg.Damaged != nil {
			c.cfg.Damaged(by, t, dealt, 0)
		}
		killer := victim
		if by != nil {
			killer = by
		}
		// from main: the hit as a training bot's shot tells it, from the body's own middle as no one dealt it: the client's hurt
		// screen (the tutorial's Biotic Field lesson, 0xB58 n1272)
		takenNotice(t, t.Entity, Vec{t.Feet[0], t.Feet[1] + t.Height/2, t.Feet[2]}, dealt, 0, nil)
		if v.Now[0] <= epsilon && (lethal || !c.Unkillable(entity)) { // the world's blow: the player's own
			v.Now[0] = 0
			v.DiedAt, v.HasDied, v.Killer = c.now, true, killer.Body()
			c.died(killer, victim, false, 0, dealt, v, nil)
			return true
		}
		if script := victim.Script(); script != nil {
			c.tellVitals(entity, v, script)
		}
		return true
	}
	return false
}

// PoolsOf are a player's body's or a bot's pools now and their most; false for any other entity (from main, combat/heal.go).
func (c *Combat) PoolsOf(entity uint32) (now, most [3]float64, ok bool) {
	for t := range c.eachTarget() {
		if t.Entity == entity {
			v := c.vitalsOf(t)
			return v.Now, v.Most, true
		}
	}
	return now, most, false
}
