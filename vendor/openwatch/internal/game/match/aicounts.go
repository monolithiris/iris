// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"

	"openwatch/internal/game/clientcomp"
	"openwatch/internal/game/modescript"
)

var _ modescript.AIFacts = modeFacts{}

// aiComponent is the AI's component (STUAIBot), which the client builds on an AI controller from its definition.
const aiComponent = 92

// AIBotEntities implements modescript.AIFacts: the entities the match holds that carry the AI's component (92, STUAIBot), of
// every team. INFERRED (STUConfigVarGetNumAIBotEntities has no client record; modescript classAIBots gives the evidence): the
// match's AI players (a mission's units, its AI teammates, the fillers), each its controller, while the match keeps it (a dead
// unit until its body's 0x0E62 destroys its controller, n92: destroys.go), when the controller its body names for an AI has the
// component (aiController); the
// training bots' controllers (botControllerDefinition); and the made entities whose definition builds it.
func (f modeFacts) AIBotEntities() int {
	m := f.m
	n := 0
	for _, p := range m.players {
		if p.bot != nil && !p.gone && m.aiController(p) {
			n++
		}
	}
	for _, b := range m.bots {
		if _, ok := m.botControllerDefinition(b); ok && !slices.Contains(m.botsGone, b) {
			n++
		}
	}
	if m.made != nil {
		for e := range m.made.Each() {
			if slices.ContainsFunc(e.Record.Components, func(c string) bool { return clientcomp.Builds(c, aiComponent) }) {
				n++
			}
		}
	}
	return n
}

// AISpawnDataEntities implements modescript.AIFacts: the made units of a spawn job (entities.Entity.HasSpawnJob: a payload
// script's CreateEntity names its job), while the match keeps them. INFERRED (STUConfigVarGetNumAISpawnDataEntities has no client
// record): the units that carry the mirrored MECAISpawnData, whose fields only a spawn job fills (its job, encounter, fight and
// makeup); a unit a graph's CreateEntity made without a job (a hero's made body) has none, and a made unit counts once, by its
// body. The server sends no MECAISpawnData.
func (f modeFacts) AISpawnDataEntities() int {
	n := 0
	if f.m.made != nil {
		for e := range f.m.made.Each() {
			if e.HasSpawnJob {
				n++
			}
		}
	}
	return n
}

// aiController reports whether an AI player's controller carries the AI's component: the controller its body's definition
// names for an AI (graph.Body.AutonomousController: a hero's m_aiController, a unit's m_defaultController) has STUAIBot, as
// every such controller of the data does.
func (m *Match) aiController(p *Player) bool {
	if m.deps.Graphs == nil {
		return false
	}
	body, ok := m.deps.Graphs.Bodies()[p.ownBodyGUID()]
	if !ok || body.AutonomousController() == 0 {
		return false
	}
	def, ok := m.deps.Graphs.EntityDef(body.AutonomousController())
	return ok && clientcomp.Created(def.Components, aiComponent)
}
