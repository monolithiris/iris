// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/stu/stuname"
)

// The one maker of a unit a spawn makes. A payload script's CreateEntity names its unit by a roster id of the active ecology
// (m_aiEcologyRosterEntryID: Retribution's 0x113F n9 and 0x13CE n4, DATA) and its spawn job (m_spawnJobID); the made entities
// make it (entities.Set.MakeEntity, the made path a CreateEntity of a hero takes under the earlier restoration) once the match has
// resolved the entry: its body (the bundle's hero's m_gameplayEntity), the controller that possesses it (the bundle's
// m_specificController, else the body's m_defaultController), the body's and controller's added scripts (the ecology-wide and
// bundle scripts), the difficulty profile of the node's m_aiDifficulty, the team of its m_explicitSpawnTeam and the job.
// INFERRED from the fields' names (the client reads neither of the node's two fields; docs/KNOWN-GAPS.md gap-archives-ai-counts).
// Retribution's payload scripts reach it: 0x113F and 0x13CE run on message 0x862, which the spawn service sends them
// (spawnlegacy.go).

var _ entities.RosterHost = madeHost{}

// RosterMaking implements entities.RosterHost.
func (h madeHost) RosterMaking(mk nodes.Making) (nodes.Making, bool) { return h.m.rosterMaking(mk) }

// rosterMaking is the making of a roster entry's unit (nodes.Making.RosterEntry) through the active ecology; false with no active
// ecology, no such entry in it, or no body of its hero.
func (m *Match) rosterMaking(mk nodes.Making) (nodes.Making, bool) {
	ecology, ok := m.activeEcologyRecord()
	if !ok {
		return mk, false
	}
	if mk.RosterEntry == 0 && mk.HeroBundle != 0 {
		// a vehicle's CreateEntity names its passengers by bundle (nodes.Making.HeroBundle): INFERRED that the server made them
		// as the ecology's units of that bundle (no client code reads the field), as a roster entry's are made
		mk.RosterEntry = rosterOfBundle(ecology, mk.HeroBundle)
	}
	unit, ok := m.deps.Graphs.RosterUnit(ecology.GUID, mk.RosterEntry)
	if !ok {
		return mk, false
	}
	body, ok := objectHost{m}.HeroBody(unit.Hero)
	if !ok {
		return mk, false
	}
	mk.Definition = body
	if definition, ok := m.deps.Graphs.Definition(body); ok && definition.Has(stuname.STUMovingPlatform) &&
		definition.Has(stuname.STUParametricMovementComponent) && !definition.Has(stuname.STUCharacterMoverComponent) {
		// The boat and gunship have hero records for their roster bundles. Their definitions give them
		// a moving platform and a parametric mover, so their decks and movement belong to the made object.
		mk.Plain = true
	}
	if unit.Controller != 0 {
		mk.Controller = unit.Controller
	}
	mk.Graphs = append(mk.Graphs, unit.BodyScripts...)
	mk.ControllerGraphs = append(mk.ControllerGraphs, unit.ControllerScripts...)
	return mk, true
}

// activeEcologyRecord is the record of the ecology the latest STUStatescriptStateAISetActiveEcology still on names, as the one
// spawn service keeps it (pveSpawning).
func (m *Match) activeEcologyRecord() (graph.Record, bool) {
	if m.waves == nil || m.deps.Graphs == nil {
		return graph.Record{}, false
	}
	r := m.waves.spawning.ecology(m.deps.Graphs)
	return r, r.GUID != 0
}
