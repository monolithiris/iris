// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "testing"

// Catches (STUConfigVarGetTeam): the team evaluator left unanswered for an entity whose filter word the world does not know but the
// match holds (a map object of no known kind). The client's answers every valid id from its component 26
// (-1 with no team bit), so Teams' answer is taken where Word has none; Word stays first, and with neither it is not settled.
func TestTeamAsksTeamsWhereTheWordIsNotKnown(t *testing.T) {
	t.Parallel()
	const known, object, other = 7, 9, 11
	e := Entities{
		Word: func(entity uint32) (uint64, bool) { return 0x800000 << 1, entity == known },
		Teams: func(entity uint32) (int, bool) {
			if entity == object {
				return -1, true
			}
			return 0, false
		},
	}
	for _, c := range []struct {
		entity uint32
		want   any
		ok     bool
	}{{known, 1, true}, {object, -1, true}, {other, nil, false}, {0, -1, true}} {
		v, ok := e.Team(c.entity)
		if ok != c.ok || (ok && v != c.want) {
			t.Errorf("Team(%d) = %v, %v; want %v, %v", c.entity, v, ok, c.want, c.ok)
		}
	}
}
