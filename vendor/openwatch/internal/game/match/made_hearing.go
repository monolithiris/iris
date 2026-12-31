// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/combat"
	"openwatch/internal/game/script/expr"
)

// hearProjectile tells the AI engine of every made controller whose living pawn is of another team than the shooter a
// projectile's flight this tick and its impact (driver.AIEngine.HearProjectile: its sound listeners, 0x162B n21's
// m_radiusProjectileImpact and m_radiusProjectileWhizzBy, DATA).
func (m *Match) hearProjectile(r *combat.Rocket, from, to combat.Vec, impact bool) {
	if m.made == nil {
		return
	}
	for e := range m.made.Each() {
		if !e.Body || e.Gone() || e.Died() || m.madeTeam(e) == r.Team {
			continue
		}
		engine, _, ok := m.made.AIOf(e.ID)
		controller, held := m.made.ControllerOf(e.ID)
		if !ok || !held {
			continue
		}
		if c := m.made.Get(controller); c != nil && c.Component() != nil {
			engine.HearProjectile(float64(c.Component().Now)/1000, r.Shooter.Body(),
				expr.Vec3{X: from[0], Y: from[1], Z: from[2]}, expr.Vec3{X: to[0], Y: to[1], Z: to[2]}, impact)
		}
	}
}
