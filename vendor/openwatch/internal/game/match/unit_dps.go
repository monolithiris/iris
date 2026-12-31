// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/combat"
	"openwatch/internal/game/script/expr"
)

const dpsFamilyClass = "STUStatescriptStateAIDPSFamily"

// unitDPSFamily is the DPS family the made controller of a unit's made body joined (AIJoinDPSFamily: the Trooper's 0x11E3 n30),
// 0 for none.
func (m *Match) unitDPSFamily(body uint32) uint64 {
	if m.made == nil {
		return 0
	}
	engine, _, ok := m.made.AIOf(body)
	if !ok {
		return 0
	}
	return engine.DPSFamily()
}

// unitDPSDamage interpolates the population endpoints from 197B n123 and
// applies a rolling one-second budget while the pawn's volley graph keeps
// firing. The stock server's DPS scheduler is unavailable.
func (m *Match) unitDPSDamage(unit uint32, victim *Player, family uint64, amount float64) float64 {
	if m.mode == nil {
		return amount
	}
	shooter := m.made.Get(unit)
	engine, _, ok := m.made.AIOf(unit)
	if shooter == nil || !ok {
		return amount
	}
	for _, instance := range m.mode.Comp.Instances() {
		for _, state := range instance.States() {
			if !state.Active || state.Node.Class != dpsFamilyClass {
				continue
			}
			configured, _ := state.EvalField("m_familyIdentifier", false).(expr.Asset)
			if configured.GUID != family {
				continue
			}
			count := 1
			for ally := range m.made.Each() {
				if ally.ID == unit || !ally.Body || ally.Gone() || ally.Died() || m.unitDPSFamily(ally.ID) != family {
					continue
				}
				if target, _, _, _ := m.made.ShooterAim(ally.ID); target == victim.body {
					count++
				}
			}
			num := func(field string) float64 { return expr.Float(state.EvalField(field, false)) }
			low, high := num("m_minDamagePopulation"), num("m_maxDamagePopulation")
			budget := num("m_minDpsByPopulation")
			if high > low {
				t := min(1, max(0, (float64(count)-low)/(high-low)))
				budget += (num("m_maxDpsByPopulation") - budget) * t
			}
			at := [3]float64{shooter.Position.X, shooter.Position.Y, shooter.Position.Z}
			budget *= engine.DPSScale(unitDist(at, victim.feet()))
			recent := m.combat.Vitals(victim.body).RecentDamage(m.now, 1, func(by combat.Combatant) bool {
				gun, _ := by.(*madeGun)
				return gun != nil && m.unitDPSFamily(gun.e.ID) == family
			})
			return min(amount, max(0, budget-recent))
		}
	}
	return amount
}
