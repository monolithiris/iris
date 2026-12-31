// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

const (
	lucioballDefinition      = 0x04000000000015DE
	lucioballRemixDefinition = 0x0400000000003B45
	lucioballShot            = 0x0240000000000670 // 0xC43 n3: the player whose impulse hit the ball
	lucioballContact         = 0x0240000000001040 // 0xC43 n122: the entity that touched the ball
)

// lucioballMaterial is the ball's where the library has no material (a data pack carries shapes but omits materials): both
// installed ball models have these values.
var lucioballMaterial = props.Material{
	Density: float64(float32(0.15)), GravityScale: 2.5, Second: 125,
	Restitution: float64(float32(0.6)), Friction: float64(float32(0.3)), Rolling: float64(float32(0.02)),
}

func isLucioball(definition uint64) bool {
	return definition == lucioballDefinition || definition == lucioballRemixDefinition
}

// 0xC43 n123 enables physical contacts. The shot entry is separate from that listener.
func (m *Match) lucioballPlayerContacts(e *entities.Entity, b *rigidBody) {
	component := e.Component()
	if component == nil {
		return
	}
	instance := component.Running(0xC43)
	if instance == nil {
		return
	}
	listener := instance.Graph.Node(123)
	if listener == nil {
		return
	}
	state := instance.MadeState(listener.State)
	for _, p := range m.players {
		if p.gone || !p.hasBody || p.mover == nil || m.combat.IsDead(p) {
			continue
		}
		c := p.mover.Capsule()
		centre := b.sphere()
		meet := contacts.CapsuleSphere(c.A, c.B, c.Radius, contacts.V3{float32(centre[0]), float32(centre[1]), float32(centre[2])}, float32(b.radius))
		if len(meet.Points) == 0 {
			continue
		}
		penetration := -float64(meet.Points[0].Separation)
		approach := 0.0
		for axis := range b.position {
			normal := float64(meet.Normal[axis])
			b.position[axis] += normal * penetration
			approach += normal * (b.velocity[axis] - p.mover.Velocity[axis])
		}
		if approach < 0 {
			for axis := range b.velocity {
				b.velocity[axis] -= float64(meet.Normal[axis]) * approach * (1 + b.restitution)
			}
		}
		if state != nil && state.Active && b.contacts[p.body] != m.tick-1 {
			m.lucioballTouch(e, p.body, lucioballContact, 0x93D)
		}
		b.contacts[p.body] = m.tick
	}
}

func (m *Match) lucioballTouch(e *entities.Entity, other uint32, message uint64, param int) {
	m.deliver(e.ID, message, &runtime.Params{ByID: map[int]expr.Value{param: expr.Entity{ID: other}}}, other)
}
