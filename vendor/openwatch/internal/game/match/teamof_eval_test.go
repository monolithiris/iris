// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/gamehost"
)

// Catches (65ABFCCC): the mode world's team evaluator answering the lobby team p.team where the client's evaluator (
// ) reads the team bits of component 26: team 4 for every player of a free-for-all match, -1 for a spectator,
// the player's team otherwise; p.team itself stays as it was.
func TestModeTeamEvaluatorReadsTheFilterWordsTeam(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		ffa  bool
		team int
		want int
	}{{false, 1, 1}, {false, 0, 0}, {true, 1, freeForAllTeam}, {true, 0, freeForAllTeam}, {false, gamehost.SpectatorTeam, -1}} {
		m := &Match{}
		m.maps.FreeForAll = c.ffa
		p := &Player{m: m, entity: 0x40, body: 0x41, hasBody: true, team: c.team}
		m.players = []*Player{p}
		for _, e := range []uint32{p.entity, p.body} {
			if got, ok := m.teamOf(e); !ok || got != c.want {
				t.Errorf("ffa %v team %d: teamOf(%#x) = %d, %v; want %d", c.ffa, c.team, e, got, ok, c.want)
			}
		}
		if p.team != c.team {
			t.Errorf("p.team changed to %d", p.team)
		}
	}
}
