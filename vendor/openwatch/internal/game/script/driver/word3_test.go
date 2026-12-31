// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "testing"

// Catches (p110_word3): Entity_IsHostile took two parties of no team (or both of the free-for-all team) of different roots for
// enemies whatever says; the client asks it there and makes them friends when both resolve a component 96 whose +0x90
// ids agree. Without a group (none the server models: Party.Group 0, the client's invalid id) they stay enemies.
func TestTwoTeamlessPartiesOfOneGroupAreNoEnemies(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name         string
		team         int
		groupA, grpB uint32
		hostile      bool
	}{
		{"no team, one group", -1, 7, 7, false},
		{"free-for-all, one group", 4, 7, 7, false},
		{"no team, two groups", -1, 7, 8, true},
		{"no team, no group", -1, 0, 0, true},
		{"free-for-all, no group", 4, 0, 0, true},
		{"team 1, other groups", 1, 7, 8, false},
	} {
		a := Party{Entity: 1, Root: 1, Team: c.team, Group: c.groupA}
		b := Party{Entity: 2, Root: 2, Team: c.team, Group: c.grpB}
		if got := IsHostile(a, b); got != c.hostile {
			t.Errorf("%s: hostile %v, want %v", c.name, got, c.hostile)
		}
	}
	// the group is asked only of two parties of one such team
	if !IsHostile(Party{Entity: 1, Root: 1, Team: -1, Group: 7}, Party{Entity: 2, Root: 2, Team: 4, Group: 7}) {
		t.Errorf("a teamless party and a free-for-all one of one group: not hostile, want hostile")
	}
}
