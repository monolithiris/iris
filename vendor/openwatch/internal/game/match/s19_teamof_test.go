// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: the Workshop's Team Of answering nothing for a Target that is no player. (a Team form with a
// Target, client lane c22) gives team 0's id 4D4F or team 1's 4D50 for a player, else the default team 4D4E ("All Teams").
func TestWorkshopTeamOfNoPlayerIsAllTeams(t *testing.T) {
	t.Parallel()
	const all, one, two = guidname.IdentifierWorkshopAllTeams, guidname.IdentifierWorkshopTeam1, guidname.IdentifierWorkshopTeam2
	m := &Match{players: []*Player{{entity: 0x100, team: 1}}, workshop: &workshopRun{teams: map[uint64]int{all: -1, one: 0, two: 1}}}
	s := workshopState{m}
	if got := s.TeamOf(0x100); got != two {
		t.Errorf("a team-1 player: %X, want %X", got, uint64(two))
	}
	if got := s.TeamOf(0x999); got != all {
		t.Errorf("no player: %X, want %X", got, uint64(all))
	}
}
