// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// What guidname.MessageDamageAmplified carries, by the ids the graphs that take it read (0x6B, position 173): the part of the
// damage the credited modifiers added (amplified_amount), the hit's whole damage, the one hit, and the strike as it was before
// any modifier (PreModAmount).
const (
	paramAmplified = 0x074D
	paramHitDamage = 0x0013
	paramHitVictim = 0x005C
	paramPreMod    = 0x074C
)

// paramHitAttacker is the attacker in the guidname.MessageDamageAmplified a health floor tells (tellFloored): Immortality Field's
// counting entry 0x1761 n40 takes 0x0A into #41, and n48 counts the save only when #41 is an enemy (or the pawn of an enemy's
// pet master).
const paramHitAttacker = 0x000A

// paramHealAmplified is guidname.MessageHealingAmplified's amount the credited modifier added (0xB97 n39, 0x1902 n70: 0x74F); the one
// healed goes as paramHitVictim (0x5C), as both entries take it.
const paramHealAmplified = 0x074F

// tellAmplified tells every entity a damage dealt modifier credits what that modifier was worth on a hit: dealt is what the
// target lost, unmodified the strike before the modifiers of both sides. The modifiers add onto 1, so each one's share of the
// hit is its amount over 1 and all the added ones. HYPOTHESIS, from the C++ server's combat; refuted by a recording in which the
// receiver's variable 0x1DC does not fit the strike by this rule.
func (c *Combat) tellAmplified(by Mods, unmodified, dealt float64, victim uint32) {
	for _, credit := range by.Credits {
		c.tellCredited(credit.Entity, guidname.MessageDamageAmplified, map[int]expr.Value{
			paramAmplified: expr.F32(dealt * credit.Amount / (1 + by.Add[DamageDealt])), paramHitDamage: expr.F32(dealt),
			paramHitVictim: expr.Entity{ID: victim}, paramPreMod: expr.F32(unmodified),
		})
	}
}

// tellHealAmplified sends each modifier's credit and the healed entity in guidname.MessageHealingAmplified.
// 0x1902 n70 receives Amplification Matrix credit. 0x0B97 n39 receives Biotic Grenade credit.
func (c *Combat) tellHealAmplified(by Mods, given, attempted float64, healed uint32) {
	for _, credit := range by.Credits {
		c.tellHealCredit(credit.Entity, healed, given*credit.Amount/(1+by.Add[HealingDealt]))
	}
	without, weight := attempted, 0.0
	for _, credit := range by.healingTaken {
		without /= 1 + credit.Amount
		weight += credit.Amount
	}
	// The target's missing health can cap the extra healing.
	if extra := given - without; extra > 0 {
		for _, credit := range by.healingTaken {
			c.tellHealCredit(credit.Entity, healed, extra*credit.Amount/weight)
		}
	}
}

func (c *Combat) tellHealCredit(credited, healed uint32, amount float64) {
	c.tellCredited(credited, guidname.MessageHealingAmplified, map[int]expr.Value{
		paramHealAmplified: expr.F32(amount), paramHitVictim: expr.Entity{ID: healed},
	})
}

// tellCredited sends a message to the statescript of the entity a modifier credits, from that entity.
func (c *Combat) tellCredited(entity uint32, message uint64, params map[int]expr.Value) {
	subject, ok := c.Resolve(entity)
	if !ok || subject.Script == nil {
		return
	}
	if script := subject.Script(); script != nil {
		script.Comp.SendMessage(message, &runtime.Params{ByID: params}, entity)
	}
}

// tellFloored sends guidname.MessageDamageAmplified to the entity a StateUnkillable credits (floorCredit) with the damage its floor
// kept off a hit (prevented, as a negative amount: a damage taken modifier's), the damage that still landed, the victim, the
// attacker and the hit's amount before the modifiers. Stand By Me (0x1761 n40 -> n42 amount < 0 -> n41 an ally -> n48 an enemy's
// hit) sums |amount| per ally into #20394 (n39) and counts an ally once, in #8980, when the sum reaches the ally's #19452 (n38;
// 0x1763 n8 sets it to a tenth of the ally's most restorable health), asking for criterion 4ECE at 4 in one field (n31).
// INFERRED: the amount is the part of the hit the floor kept off, the reading of a negative amplified amount from a modifier
// that takes damage away (no recording of a retail field's message).
func (c *Combat) tellFloored(floor *runtime.State, shooter Combatant, victim uint32, prevented, landed, unmodified float64) {
	credit := floorCredit(floor)
	if credit == 0 || prevented <= 0 {
		return
	}
	var attacker uint32
	if shooter != nil {
		attacker = shooter.Body()
	}
	c.tellCredited(credit, guidname.MessageDamageAmplified, map[int]expr.Value{
		paramAmplified: expr.F32(-prevented), paramHitDamage: expr.F32(landed), paramHitVictim: expr.Entity{ID: victim},
		paramHitAttacker: expr.Entity{ID: attacker}, paramPreMod: expr.F32(unmodified),
	})
}
