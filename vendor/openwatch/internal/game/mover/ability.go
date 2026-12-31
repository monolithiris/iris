// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import "openwatch/internal/game/commands"

// Ability is a movement mechanism a body can have. The mover keeps an ordered list of them and, at the points of a tick
// where a mechanism acts, asks each one in that order through the optional hook interfaces below. The mechanisms are
// named after what they do, and what calls their Start functions decides which body gets one. The climbs of a wall (wallclimb.go)
// and of a ledge (ledge.go) are none of them: each is the controller of a statescript state class.
type Ability interface {
	// Name is what Mover.Ability finds it by.
	Name() string
}

// The hooks an ability may implement.
type (
	// tickBeginner acts at the start of a tick, after the aim is taken.
	tickBeginner interface {
		beginTick(m *Mover, dt float64, command commands.Command)
	}
	// carrier says the ability moves the body itself, so gravity does not act.
	carrier interface {
		carries() bool
	}
	// airControlScaler scales the acceleration in the air (the mods' value first).
	airControlScaler interface {
		airControl() float64
	}
	// velocityEnder acts when the velocity phase is done and the move is still to come.
	velocityEnder interface {
		afterVelocity(m *Mover, dt float64, grounded, jump bool)
	}
)

// Ability is the body's ability of that name, nil if it has none.
func (m *Mover) Ability(name string) Ability {
	for _, a := range m.abilities {
		if a.Name() == name {
			return a
		}
	}
	return nil
}

// Abilities are the names of the body's abilities in order.
func (m *Mover) Abilities() []string {
	names := make([]string, len(m.abilities))
	for i, a := range m.abilities {
		names[i] = a.Name()
	}
	return names
}

// give adds an ability at the end of the list, replacing one of its name.
func (m *Mover) give(a Ability) {
	m.take(a.Name())
	m.abilities = append(m.abilities, a)
}

// take removes the ability of that name. The list is made anew, so a hook loop over the old one goes on safely.
func (m *Mover) take(name string) {
	var list []Ability
	for _, a := range m.abilities {
		if a.Name() != name {
			list = append(list, a)
		}
	}
	m.abilities = list
}

// carried reports whether an ability, or a dash this tick, moves the body itself (no gravity).
func (m *Mover) carried() bool {
	if m.kit.carry {
		return true
	}
	for _, a := range m.abilities {
		if c, ok := a.(carrier); ok && c.carries() {
			return true
		}
	}
	return false
}

func (m *Mover) beginAbilities(dt float64, command commands.Command) {
	for _, a := range m.abilities {
		if h, ok := a.(tickBeginner); ok {
			h.beginTick(m, dt, command)
		}
	}
}

func (m *Mover) endVelocityAbilities(dt float64, grounded, jump bool) {
	for _, a := range m.abilities {
		if h, ok := a.(velocityEnder); ok {
			h.afterVelocity(m, dt, grounded, jump)
		}
	}
}

// airControl is the scale of the air acceleration the abilities give: 1 with none.
func (m *Mover) airControl(rate float64) float64 {
	for _, a := range m.abilities {
		if h, ok := a.(airControlScaler); ok {
			rate *= h.airControl()
		}
	}
	return rate
}
