// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/modescript"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// The match answers the navigation facts of every AI controller's graphs (driver.AINavigation): a made controller's
// (entities.Set), a mission unit's or hero bot's (heroBrainOf) and a training bot's (brainOf), all from the one navigation.

var (
	_ driver.AINavigation     = madeHost{}
	_ driver.AINavigationCuts = madeHost{}
)

// Navigation implements driver.AINavigation: the map's navigation.
func (h madeHost) Navigation() *nav.Grid { return h.m.navigation() }

// Cuts implements driver.AINavigationCuts: what the map's doors, breakables and marked objects take out of the walkable set now.
func (h madeHost) Cuts() []nav.Box { return h.m.pathCuts() }

// Stand implements driver.AINavigation: where an entity stands and its yaw (Place).
func (h madeHost) Stand(entity uint32) (expr.Vec3, float64, bool) { return h.Place(entity) }

// AIOf implements driver.AINavigation: the AI engine of a controller, or of the controller that plays a body, and that body.
func (h madeHost) AIOf(entity uint32) (*driver.AIEngine, uint32, bool) {
	m := h.m
	if entity == 0 {
		return nil, 0, false
	}
	if m.made != nil {
		if e, pawn, ok := m.made.AIOf(entity); ok {
			return e, pawn, true
		}
	}
	for _, p := range m.players {
		if p.gone || p.bot == nil || p.bot.brain == nil || p.bot.brain.failed {
			continue
		}
		if p.entity == entity || p.hasBody && p.body == entity {
			return p.bot.brain.engine, p.body, true
		}
	}
	for controller, br := range m.brains {
		if br.failed || br.pawn == nil {
			continue
		}
		if controller == entity || br.pawn.Entity == entity {
			return br.engine, br.pawn.Entity, true
		}
	}
	return nil, 0, false
}

// addModeAIHints keeps the authored markers that C88 n5 asks for.
func (m *Match) addModeAIHints() {
	first, ok := m.deps.Graphs.FirstEntity(m.maps.MapGUID)
	if !ok {
		return
	}
	m.modePlay.aiHints = map[uint64]uint32{}
	for _, p := range m.deps.Graphs.Placeables(m.maps.MapGUID) {
		hint := data.GUID(p.Instance("STUECHintPointInstanceData")["m_identifier"])
		if hint == 0 {
			continue
		}
		entity := 0x80000000 | uint32(first+p.Index)
		m.modePlay.aiHints[hint] = entity
		m.modePlay.points[entity] = modescript.Point{
			Entity: entity, Position: expr.Vec3{X: p.Position[0], Y: p.Position[1], Z: p.Position[2]}, Rotation: p.Rotation,
		}
	}
}

func (h madeHost) AIHintPoint(identifier uint64) (uint32, bool) {
	entity, known := h.m.modePlay.aiHints[identifier]
	return entity, known
}
