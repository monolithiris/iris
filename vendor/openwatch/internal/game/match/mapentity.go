// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// modeDefinition is the definition the mode entity (GameModeEntity) is made of and its create names: guidname.EntityGameMode
// (003:16B2) on every map. The stock client takes the mode entity to be the first entity with component 114 (0x72, MECGameMode,
// STUGameModeComponent: getter over the list; sends the kill feed's events to it, reads the winner
// team from it; tools/SAMPLER.md, game/systems/kill-feed.md; definition 16B2 in the research recordings), and builds
// an entity's component mask from its definition alone. Of the
// definitions only 16B2 holds STUGameModeComponent; STUEntityDefinition names no parent definition (its fields: m_componentMap,
// m_childEntityData, the AI m_aiController, the controller m_defaultController, m_binaryCRC), so no definition inherits it. The map +0xF0
// definitions (003:F4A Numbani, 003:12E0 Lijiang Tower, 003:BB4 Nepal ...) hold STUPvPGameComponent (no client component
// index), STUStatescriptComponent and STUVoiceSetComponent but not 114: they cannot be the client's mode entity, and are made as
// the map's own entity beside it (startMapEntity, nb2). nb1 named 16B2 on the wire but kept the map definition's graphs on the
// mode entity's component: the live HUD then showed "Waiting for players" through a running match (w103, 2026-10-29 21:31).
func (m *Match) modeDefinition() uint64 { return guidname.EntityGameMode }

// startMapEntity makes the map's own entity (the map asset's +0xF0 entity definition, graph.Store.MapEntity) at map load
// the map's origin, as a made entity, when it is not the mode entity: the server runs its graphs and sends its create, from
// which the client runs their ClientOnly presentation nodes. The stock client never reads the map's +0xF0 itself (kb
// map-asset-entity: MAPDATA on_load skips it), and the graphs (1E1, B5, 10F, 7EE, 29.) are shared graphs with
// ClientOnly nodes (tools/mapent), so the entity can only reach the client through the server. It stands at the
// origin with no turn: the data gives it no place (cv20: the 003 definition carries no transform and is referenced by the two
// map headers alone, no placement record of any map names it), and its graphs read no position of their own entity.
//
// It is made only when the mode's graph does not draw the HUD (modeFromGraph false: a hand-run mode). Its graphs are the
// legacy mode HUD and its framework (B5, 10F, 7EE, 29, C8A start C36, which runs C37/C38/C3A/C41 and 11A6/3F2), and their
// client-only presenters hang on the HUD slots the mode graph's own HUD uses (#11445, a ClientOnlySharedVars slot: 1FEB pos 19,
// 1FEE). The client builds the definition's graphs itself from the create (entities/script.go numbers them 1..N for it), so no
// frame keeps them off the screen, and B5 has no switch a synced variable reaches: its root presenter n57 shows while its
// own 0x3B is 0 to 2 (no graph writes it, it is not synced), and the title n61 under it draws #1923, which n19 takes from #405,
// set only by message 0x2D (sent by 1225 alone): "WAITING FOR PLAYERS" (n23, 0x104) over the mode's timer box all match long (live
// 2026-12-06, Eichenwalde and Numbani). The maps whose asset names no +0xF0 (King's Row, Hanamura) never had the entity
// and draw the mode's HUD alone. Made, its graphs idle on game-message entries (11A6 on 0x8D7/0x694/0x8E9, C36 on 0x830, 3F2 on
// 0xEDF, 29 on 0x680/0x681/0xAEB): the hand gate reaches them (gate in ultimate.go), and the mode graph's world signals where a
// mode graph runs for the Range alone (holdModeSignals).
//
// A mission makes none: Rialto's +0xF0 runs Waiting For Players 0xC36 and 0x10F, and C36's 0x830 is held only by 0x1C7, not among the
// graphs the mission's mode runs at its start (INFERRED that it never comes), so "WAITING" stood over the line-up until the entity's life
// ended, 83 s in (live 21:43; the build that played the line-up had no such entity).
func (m *Match) startMapEntity() {
	if m.deps.Graphs == nil || m.deps.Settings.NoMadeEntities || m.waves != nil || m.modeFromGraph() {
		return
	}
	def, ok := m.deps.Graphs.MapEntity(m.maps.MapGUID)
	if !ok {
		return
	}
	id, made := m.madeSet().MakeEntity(nodes.Making{Definition: def, Position: expr.Vec3{}})
	if !made {
		return
	}
	m.mapEntity = id
	if script := m.made.Get(id).Script(); script != nil {
		m.holdModeSignals(script)
		m.gate(script)
	}
	m.logf("map entity %016X made as %08X", def, id)
}
