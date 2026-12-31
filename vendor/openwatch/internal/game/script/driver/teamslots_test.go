// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// TestBodyWorldTeamSlots: the team-slots class answers the match's team list, 0 for a team it does not
// have, and is left to Native without one.
func TestBodyWorldTeamSlots(t *testing.T) {
	t.Parallel()
	w := &BodyWorld{}
	if _, ok := w.Fact(expr.TeamSlotsClass, 0, nil, nil); ok {
		t.Fatal("answered without a team list")
	}
	w.TeamSlots = func(team int) (int, bool) { return map[int]int{0: 6, 1: 5}[team], team == 0 || team == 1 }
	for team, want := range map[int]int{0: 6, 1: 5, -1: 0} {
		if v, ok := w.Fact(expr.TeamSlotsClass, uint32(int32(team)), nil, nil); !ok || v != want {
			t.Errorf("team %d: %v %v, want %d", team, v, ok, want)
		}
	}
}
