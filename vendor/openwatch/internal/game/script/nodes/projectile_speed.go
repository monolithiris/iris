// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"sync/atomic"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// projectileSpeedClass is the projectile speed state (STUStatescriptStateModifyProjectile; Moira's healing orb 0x10FF st4 n10: 0.275 while it has a
// target, Ashe's and Echo's graphs hold it too).
const projectileSpeedClass = stuname.STUStatescriptStateModifyProjectile

// projectileSpeed applies m_movementScale to a projectile's flight step while active and resets it to 1.0 on end.
// Last write wins: a begin sets the scaled speed factor while preserving the velocity vector, and an end restores 1.0.
type projectileSpeed struct {
	runtime.Base
	order int64
	ended int64   // order of the last end's write of 1 (0 = none since the begin)
	speed float64 // m_movementScale evaluated at the begin, as the client does
}

var projectileSpeedOrder atomic.Int64

func registerProjectileSpeed(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &projectileSpeed{Base: runtime.Base{State: s}} }, projectileSpeedClass)
}

func (p *projectileSpeed) OnEnter() {
	p.order, p.ended = projectileSpeedOrder.Add(1), 0
	p.speed = p.value()
}

// OnEnd is the end: it writes 1 to the component's +0x3AC.
func (p *projectileSpeed) OnEnd(bool) { p.ended = projectileSpeedOrder.Add(1) }

func (p *projectileSpeed) value() float64 {
	if field := p.Field(stuname.M_movementScale); field != nil {
		return expr.Float(p.Evaluate(field, false))
	}
	return 1
}

// ProjectileSpeed is the share of its speed a projectile entity's component moves at (the client's component +0x3AC): the
// last write: the m_movementScale of the state that began last, or 1 when an end (or no state) wrote last.
func ProjectileSpeed(c *runtime.Component) float64 {
	if c == nil {
		return 1
	}
	speed, last := 1.0, int64(0)
	for _, inst := range c.Instances() {
		for _, s := range inst.States() {
			p, ok := s.H.(*projectileSpeed)
			if !ok {
				continue
			}
			if s.Active && p.order > last {
				speed, last = p.speed, p.order
			}
			if p.ended > last {
				speed, last = 1, p.ended
			}
		}
	}
	return speed
}
