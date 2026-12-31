// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// TestBodyWorldParticipantAt: STUConfigVarGetPlayerAtSlot answers the participant of the team (the entity argument) at
// the slot m_slot, the null entity when none has them, and is left to Native without the match's participants.
func TestBodyWorldParticipantAt(t *testing.T) {
	t.Parallel()
	w := &BodyWorld{}
	if _, ok := w.Fact(expr.ParticipantAtClass, 1, expr.Config{"m_slot": 2}, nil); ok {
		t.Fatal("answered without participants")
	}
	w.ParticipantAt = func(team, slot int) (uint32, bool) {
		if team == 1 && slot == 2 {
			return 0x40, true
		}
		return 0, true
	}
	if v, ok := w.Fact(expr.ParticipantAtClass, 1, expr.Config{"m_slot": 2}, nil); !ok || v != (expr.Entity{ID: 0x40}) {
		t.Fatalf("team 1 slot 2: %v %v, want entity 0x40", v, ok)
	}
	if v, ok := w.Fact(expr.ParticipantAtClass, 0, expr.Config{"m_slot": 2}, nil); !ok || v != (expr.Entity{}) {
		t.Fatalf("team 0 slot 2: %v %v, want the null entity", v, ok)
	}
}
