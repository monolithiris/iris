// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import "testing"

// A body has no breakable component, so the stick block's plain int does not decide a body hit: its entity flag does, as the
// client's entity hit reads it; on a breakable entity 2 sticks and 1 does not, whatever the flag.
func TestAStickBlocksIntDecidesOnlyABreakableEntity(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		character int
		entity    bool
		body      bool // sticks to a body
		breakable bool // sticks to a breakable entity
	}{
		{0, true, true, true},
		{0, false, false, false},
		{1, true, true, false},
		{1, false, false, false},
		{2, true, true, true},
		{2, false, false, true},
	} {
		st := &Stick{Max: 1, Character: tc.character, Entity: tc.entity}
		if got := (Flight{Stick: st}).sticksOn(rocketHit{body: true}, 0); got != tc.body {
			t.Errorf("int %d, entity flag %v: sticks to a body %v, want %v", tc.character, tc.entity, got, tc.body)
		}
		if got := st.entitySticks(true); got != tc.breakable {
			t.Errorf("int %d, entity flag %v: sticks to a breakable entity %v, want %v", tc.character, tc.entity, got, tc.breakable)
		}
	}
}
