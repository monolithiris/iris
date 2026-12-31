// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// teamListHostile is the client's test of 288D's condition: whether the
// entity of other is an enemy of the local player viewer; a teamless spectator is hostile to team 1 alone, both
// ways (driver.teamHostileTo).
func teamListHostile(viewer, other *Player) bool {
	switch {
	case viewer.spectator() && other.spectator():
		return false
	case viewer.spectator():
		return other.team == 1
	case other.spectator():
		return viewer.team == 1
	}
	return viewer.team != other.team
}

// A spectator who joins a game whose team 0 is full puts no seventh row on any client's hero select team list: each client's
// list (288B v3179) holds its own entry and every other player whose team list entry (288D) it was sent and does not call an
// enemy, and the list is for a team of six (20301 +0x61). Before, the spectator's client listed the six of team 0 beside
// itself and every team 0 client the spectator beside its six (community report: the game crashed on joining a full game
// as spectator).
func TestASpectatorInAFullGameIsOnNoTeamList(t *testing.T) {
	t.Parallel()
	var who []sceneHero
	for i := range 12 {
		who = append(who, sceneHero{"P", guidname.HeroSoldier76, i % 2})
	}
	s := newSceneTuned(t, [2]int{6, 6}, nil, who...)
	a := s.a
	watcher := a.joinWithSpec(gamehost.PlayerSpec{Account: 99, Name: "Spectator", Team: gamehost.SpectatorTeam})
	a.spawn(watcher)
	a.run(2)
	size := a.m.maps.TeamSizes[0]
	for _, viewer := range append(append([]*Player{}, s.order...), watcher) {
		rows := 1 // its own entity's 288D
		for _, other := range append(append([]*Player{}, s.order...), watcher) {
			shown := viewer.shown[other.entity]
			if other == viewer || shown == nil || shown.script.Last() == 0 || teamListHostile(viewer, other) {
				continue
			}
			rows++
		}
		if rows > size {
			t.Errorf("%s (team %d) lists %d players on a team list for %d", viewer.name, viewer.team, rows, size)
		}
		if !viewer.spectator() && rows != size {
			t.Errorf("%s (team %d) lists %d players, want its full team of %d", viewer.name, viewer.team, rows, size)
		}
	}
}
