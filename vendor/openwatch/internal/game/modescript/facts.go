// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import "openwatch/internal/game/script/expr"

// Facts is what a mode's graph asks that no graph data holds: the match's players, where things are, how big the teams are. The match
// implements it (internal/game/match/modeplay.go), and it is called on the goroutine that steps the Runner. A run without it (offline
// tests) knows no player, place or team: the list of the players' bodies is empty then and the other classes have no answer.
type Facts interface {
	// PlayerBodies lists one body per player in slot order, from the controlled or primary possession slot.
	PlayerBodies(primary bool) []uint32
	// Position is where an entity is, a body at its feet; false for one the match does not place.
	Position(entity uint32) (expr.Vec3, bool)
	// TeamSlots is how many places the game's team list has for a team (the lobby entry's +0x61); false for a team it does not have.
	TeamSlots(team int) (int, bool)
	// TeamPlayers is how many players are on a team.
	TeamPlayers(team int) int
	// WithFlags are the bodies that carry any flag of the mask, in entity order, and FlagsOf one body's flags, 0 for an entity that is
	// no body. A tag spec that names flags and no tag lists them: the players in reach of a control point.
	WithFlags(mask uint32) []uint32
	FlagsOf(entity uint32) uint32
	// ControllerOf is the player entity that controls an entity: a player's own entity or body gives the player's entity; false
	// for an entity that is no player's (STUConfigVarGetPrimaryPossessorEntity).
	ControllerOf(entity uint32) (controller uint32, known bool)
	// Players are the entities of the match's players who have not left (their controllers), in the order they joined
	// (STUConfigVarGameParticipantsList).
	Players() []uint32
	// MapListsMode says whether the map the match is played on lists the game mode as one of its own (STUConfigVarIsGameModeSupportedByCurrentMap).
	MapListsMode(mode uint64) bool
}

// DefinitionFacts are Facts that know the definition an entity was made from (a player's body, a made entity): the mode world's
// answer to STUConfigVarGetEntityDefinition and STUConfigVarIsMatchingAIGameplayType (World.DefinitionOf).
type DefinitionFacts interface {
	DefinitionOf(entity uint32) (uint64, bool)
}

// AIFacts are Facts that know the match's AI entities: the mode world's answer to the two counts of classAIBots and
// classAISpawned (World.Native).
type AIFacts interface {
	// AIBotEntities is how many entities of the match carry the AI's component (92, STUAIBot): its AI controllers, of
	// every team, a dead unit's until the unit is taken away.
	AIBotEntities() int
	// AISpawnDataEntities is how many of the match's units the spawn service made (the entities that carry the mirrored
	// MECAISpawnData), a dead unit's until the unit is taken away.
	AISpawnDataEntities() int
}
