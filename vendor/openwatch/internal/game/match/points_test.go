// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// A spawn room serves a team only while the mode holds its message up, and its team is the room's own variable then: on Temple of
// Anubis in Assault the mode holds the first point's two rooms up, one a team, and the later rooms serve no one. The heal is the
// team body script's 400 a second.
func TestASpawnRoomServesItsTeamWhileTheModeHoldsItUp(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapTempleOfAnubis, guidname.ModeAssault, "Assault", false, []int{1, 1})
	if !ok {
		t.Skip("no Temple of Anubis in the map table")
	}
	a := newBenchWith(t, game, nil)
	a.join(1, "blue", 0)
	a.join(2, "red", 1)
	a.run(3)
	if a.m.roomHeal != 400 {
		t.Errorf("a room heals %v a second, want the body script's 400", a.m.roomHeal)
	}
	served, idle := [2]int{}, 0
	for _, room := range a.m.rooms {
		held := room.runner.Comp.Holds(room.names.Message)
		team := room.team()
		t.Logf("room %08X held %v team %d", room.area.Entity(), held, team)
		switch {
		case team == 0 || team == 1:
			served[team]++
			if !held {
				t.Errorf("room %08X serves team %d with its message down", room.area.Entity(), team)
			}
		case !held:
			idle++
		}
	}
	if served[0] == 0 || served[1] == 0 || idle == 0 {
		t.Errorf("rooms serving each team %v and serving no one %d, want some of each", served, idle)
	}
}
