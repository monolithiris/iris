// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// Catches: STUConfigVarGetEntityIsOmniscientSpectator answering anything but "spectator bit set and no team bit" of the
// entity's filter word, or settling for an entity whose word the world does not know (gp10).
func TestBodyWorldTeamlessSpectator(t *testing.T) {
	words := map[uint32]uint64{
		0x20: runtime.SpectatorBit | 0x00040001,  // a spectator: no team bit
		0x30: runtime.SpectatorBit | 0x800000<<1, // spectator bit with a team: false
		0x40: 0x00040001 | 0x800000,              // a team-0 player: false
		0x50: 0,                                  // no bits at all: false
	}
	w := &BodyWorld{body: 0x10, FilterFacts: func(entity uint32) (EntityFacts, bool) {
		word, ok := words[entity]
		return EntityFacts{Word: word}, ok
	}}
	want := map[uint32]bool{0x20: true, 0x30: false, 0x40: false, 0x50: false}
	for entity, expect := range want {
		if v, ok := w.Fact(expr.TeamlessSpectatorClass, entity, nil, nil); !ok || v != expect {
			t.Fatalf("entity %X: %v %v, want %v", entity, v, ok, expect)
		}
	}
	if v, ok := w.Fact(expr.TeamlessSpectatorClass, 0x60, nil, nil); ok {
		t.Fatalf("unknown entity settled: %v", v)
	}
	if v, ok := expr.NoEntityAnswer(expr.TeamlessSpectatorClass); !ok || v != nil {
		t.Fatalf("null id: %v %v, want no value", v, ok)
	}
}
