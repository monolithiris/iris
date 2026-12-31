// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/game/entities"
	"openwatch/internal/game/mapobjs"
)

// The team indices the graphs give entities (STUStatescriptActionSetTeamIndex, nodes.TeamIndexWorld), after commit
// c6a7e5c6 (nodes/team.go, mapobjs/team.go, driver/engine_state.go): a made entity keeps its own (entities.Entity.TeamIndex),
// which its facts as a target (searchWorld.Facts) and its filter word (entities.Set.Word, madeHost.TeamWord) answer from then on;
// a map object's is the match's (objectTeams), which its facts answer. A player's or a training bot's team is its team choice's
// (gap-team-choice): a graph's index for one is not taken, and the node notes it.

var (
	_ entities.TeamWorder   = madeHost{}
	_ mapobjs.TeamIndexHost = objectHost{}
)

// setTeamIndex gives a made entity or a map object the team index a graph names; false for any other entity.
func (m *Match) setTeamIndex(entity uint32, team int) bool {
	if m.made != nil && m.made.SetTeamIndex(entity, team) {
		return true
	}
	if m.objects != nil && m.objects.Runner(entity) != nil {
		if m.objectTeams == nil {
			m.objectTeams = map[uint32]int{}
		}
		m.objectTeams[entity] = team
		return true
	}
	return false
}

// SetTeamIndex implements mapobjs.TeamIndexHost.
func (h objectHost) SetTeamIndex(entity uint32, team int) bool { return h.m.setTeamIndex(entity, team) }

// TeamWord implements entities.TeamWorder: the team bit of team 0 or 1, as a player's (Player.teamBit), none for -1; false for
// another index (4, everyone's enemy: the bit the client gives it is not read).
func (h madeHost) TeamWord(team int) (uint64, bool) {
	switch team {
	case 0, 1:
		return uint64(teamBit) << uint(team), true
	case -1:
		return 0, true
	}
	return 0, false
}

// madeTeam is a made entity's team as a target: the index a graph gave it, else its master's; -1 for none.
func (m *Match) madeTeam(e *entities.Entity) int {
	if team, given := e.TeamIndex(); given {
		return team
	}
	for _, p := range m.players {
		if p.entity == e.Master {
			return p.team
		}
	}
	return -1
}

// objectTeam is the team index a graph gave a map object; false when none did.
func (m *Match) objectTeam(entity uint32) (int, bool) {
	team, ok := m.objectTeams[entity]
	return team, ok
}
