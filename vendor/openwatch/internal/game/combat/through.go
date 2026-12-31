// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"slices"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/runtime"
)

// Shots that pass through an entity and change: Baptiste's Amplification Matrix (entity 0x2B50, graph 0x1909) is a made entity
// whose statescript holds two combat modifiers that are on while it stands, n12 damage dealt (0x...317) and n9 healing dealt
// (0x...319), each adding 1 (m_operation 0, m_modification 1), refusing strikes tagged NoDamageBoost 0x3FCE and NoAmpMatrix 0x54AA,
// crediting the matrix's owner (m_instigatorEntity, who is told guidname.MessageDamageAmplified: amplified.go). Nothing hits the matrix (no health pool,
// and its receiver 0x...51 answers 0 to every cast filter but 0x...10B), so its modifiers cannot be a dealer's or a target's:
// they are the modifiers of a shot that went through it.
//
// PassArena gives, for a stretch of a shot's flight, the made entities it passes through. The strike then takes their dealt
// modifiers on top of its shooter's (modScaleThrough). HYPOTHESIS (gap-pass-through): the engine's own cast with the filter
// 0x...10B is what finds them (its entity stage meets entities alone: no map category, shapes 1, the entity mask 1<<48 every
// made entity's scene flags hold; no graph names it (graph cache d83) and the client image loads no such GUID, so it is no client
// cast), a receiver that answers it non-zero is passed through (the matrix 0x...51 1 / 1, barriers 0x...2A 1 / 1: they carry
// no dealt modifier, so nothing changes), and only a shot of the entity's own side takes its modifiers (the receiver answers a
// foe too; the matrix "amplifies allied projectiles"). Refuted by a retail shot through a matrix whose damage is not doubled,
// or an enemy's shot through it that is.
type PassArena interface {
	PassedThrough(origin, direction Vec, length float64, shooter uint32) []uint32
	// PassComponent is the statescript component of an entity PassedThrough gave (nil: it is gone or has none).
	PassComponent(entity uint32) *runtime.Component
}

// An Amplifier is a shooter whose shots count as shot through an Amplification Matrix (the .lamp test command).
type Amplifier interface{ Amplifies() bool }

// everyMatrix stands in a strike's list of passed entities for the matrix of an Amplifier. No entity has the id.
const everyMatrix = ^uint32(0)

// matrixMods are the modifiers of the Amplification Matrix's graph (DATA 0x1909 n12 and n9: 1 added to the damage and the healing
// dealt, refusing the tags NoDamageBoost and NoAmpMatrix).
func matrixMods(kind int, tags []uint64) Mods {
	m := NewMods()
	if slices.Contains(tags, guidname.TypeIdentifier|0x3FCE) || slices.Contains(tags, guidname.TypeIdentifier|0x54AA) {
		return m
	}
	m.Add[kind], m.Count = 1, 1
	return m
}

// passesOn are the entities a shooter's stretch of flight passes through (PassArena), each once, added to seen.
func (c *Combat) passesOn(seen []uint32, shooter Combatant, origin, direction Vec, length float64) []uint32 {
	a, ok := c.cfg.Arena.(PassArena)
	if !ok || shooter == nil || length <= 0 {
		return seen
	}
	if amplifier, ok := shooter.(Amplifier); ok && amplifier.Amplifies() && !slices.Contains(seen, everyMatrix) {
		seen = append(seen, everyMatrix)
	}
	for _, e := range a.PassedThrough(origin, direction, length, shooter.Body()) {
		if !slices.Contains(seen, e) {
			seen = append(seen, e)
		}
	}
	return seen
}

// throughMods are the dealt modifiers of the kind (DamageDealt or HealingDealt) of the entities a strike passed through, as
// ModsOf reads each one's statescript.
func (c *Combat) throughMods(through []uint32, kind int, tags []uint64, source, target uint32) Mods {
	m := NewMods()
	a, ok := c.cfg.Arena.(PassArena)
	if !ok {
		return m
	}
	for _, e := range through {
		comp := a.PassComponent(e)
		if comp == nil {
			continue
		}
		one := ModsOf(comp, kind, tags, source, target)
		for k := range m.Add {
			m.Add[k] += one.Add[k]
			m.Mul[k] *= one.Mul[k]
		}
		m.Count += one.Count
		m.Unread += one.Unread
		m.Credits = append(m.Credits, one.Credits...)
	}
	if m.Count == 0 && slices.Contains(through, everyMatrix) { // a real matrix's modifiers are not doubled again
		return matrixMods(kind, tags)
	}
	return m
}

// modScaleThrough is modScaleBy with the dealt modifiers of the entities the strike passed through added to the dealer's.
func (c *Combat) modScaleThrough(by, on *runtime.Component, heal bool, tags []uint64, source, target uint32, through []uint32) (float64, Mods) {
	if len(through) == 0 {
		return modScaleBy(by, on, heal, tags, source, target)
	}
	dealt, taken := DamageDealt, DamageTaken
	if heal {
		dealt, taken = HealingDealt, HealingTaken
	}
	a, b := ModsOf(by, dealt, tags, source, target), ModsOf(on, taken, tags, source, target)
	extra := c.throughMods(through, dealt, tags, source, target)
	for k := range a.Add {
		a.Add[k] += extra.Add[k]
		a.Mul[k] *= extra.Mul[k]
	}
	a.Count += extra.Count
	a.Unread += extra.Unread
	a.Credits = append(a.Credits, extra.Credits...)
	if a.Count == 0 && b.Count == 0 && a.Unread == 0 && b.Unread == 0 {
		return 1.0, a
	}
	a.healingTaken = b.healingTaken
	return Scaled(1.0, heal, &a, &b), a
}
