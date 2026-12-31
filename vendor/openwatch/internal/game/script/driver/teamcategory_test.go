// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/collision"
)

// teamCategory reads the team bits of the body's filter word as does: team 0's 0x800000 queries as 0x08, team 1's
// 0x1000000 as 0x10, and the free-for-all's 0x8000000, the spectators' 0x10000000 and an unknown word (0) as both teams' 0x18.
// The team bits the match gives with the communication off (BodyWorld.Team, ORed in by FindAim) count alike. After glorp-doom's
// TestTheFindersTeamCategoryOfEachFilterWord.
func TestTheFindersTeamCategoryOfEachFilterWord(t *testing.T) {
	for _, c := range []struct {
		filter, team uint64
		want         int
	}{
		{0x800000 | 1, 0, collision.Team0},
		{0x1000000, 0, collision.Team1},
		{0x8000000, 0, collision.Mover},
		{0x10000000, 0, collision.Mover},
		{0, 0, collision.Mover},
		{0, 0x1000000, collision.Team1},
	} {
		if got := teamCategory(c.filter | c.team); got != c.want {
			t.Errorf("filter word %#x, team %#x: queries as %#x, want %#x", c.filter, c.team, got, c.want)
		}
	}
}
