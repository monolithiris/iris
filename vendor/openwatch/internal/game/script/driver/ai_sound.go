// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "openwatch/internal/game/script/expr"

// HearProjectile supplies an actual swept flight segment and optional impact
// to the same authored sound listener as Hear. The host supplies hostility
// and collision; each listener supplies its own radii and output variables.
func (e *AIEngine) HearProjectile(seconds float64, shooter uint32, from, to expr.Vec3, impact bool) {
	dx, dy, dz := to.X-from.X, to.Y-from.Y, to.Z-from.Z
	lengthSquared := dx*dx + dy*dy + dz*dz
	distanceSquared := func(a, b expr.Vec3) float64 {
		x, y, z := a.X-b.X, a.Y-b.Y, a.Z-b.Z
		return x*x + y*y + z*z
	}
	for _, key := range e.order {
		state := e.on[key]
		at, placed := state.Fields[listenLocation].(expr.Vec3)
		if state.Class != soundListenerClass || !placed || state.Out == nil || state.Read == nil {
			continue
		}
		radius := expr.Float(state.Read("m_radiusProjectileImpact", 0, nil))
		heard := impact && radius > 0 && distanceSquared(at, to) <= radius*radius
		if !heard && lengthSquared > 0 {
			radius = expr.Float(state.Read("m_radiusProjectileWhizzBy", 0, nil))
			t := min(1, max(0, ((at.X-from.X)*dx+(at.Y-from.Y)*dy+(at.Z-from.Z)*dz)/lengthSquared))
			nearest := expr.Vec3{X: from.X + t*dx, Y: from.Y + t*dy, Z: from.Z + t*dz}
			heard = radius > 0 && distanceSquared(at, nearest) <= radius*radius
		}
		if heard {
			state.Out(listenOutTime, seconds)
			state.Out(listenOutEntity, expr.Entity{ID: shooter})
		}
	}
}
