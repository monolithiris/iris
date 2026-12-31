// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// Catches: STUConfigVarIsCosmeticallyHostileTeam answering anything but the team's hostility to the body's player: a
// teamless spectator sees team 1 hostile, a neutral player every other team, else -1/4 hostile, same team not (gp13).
func TestBodyWorldTeamHostile(t *testing.T) {
	team := func(n int) uint64 { return 0x800000 << n }
	cases := []struct {
		word uint64
		team int
		want bool
	}{
		{0x40001 | team(0), 0, false}, {0x40001 | team(0), 1, true}, {0x40001 | team(1), -1, true},
		{0x40001 | team(1), 4, true}, {0x40001 | team(4), 4, true},
		{runtime.SpectatorBit, 1, true}, {runtime.SpectatorBit, 0, false}, {runtime.SpectatorBit, -1, false},
		{runtime.SpectatorBit | team(0), 0, false}, {runtime.SpectatorBit | team(0), 1, true},
	}
	for _, c := range cases {
		w := &BodyWorld{body: 0x10, Filter: c.word}
		if v, ok := w.Fact(expr.TeamHostileClass, uint32(int32(c.team)), nil, nil); !ok || v != c.want {
			t.Errorf("word %X team %d: %v %v, want %v", c.word, c.team, v, ok, c.want)
		}
	}
	if v, ok := (&BodyWorld{body: 0x10}).Fact(expr.TeamHostileClass, 1, nil, nil); ok {
		t.Errorf("unknown word settled: %v", v)
	}
	w := &BodyWorld{SavedSettings: map[uint32]uint64{0x00E0A1C7: 7}}
	if v, ok := w.Fact(expr.PlayerSettingClass, 0x00E0A1C7, nil, nil); !ok || v != 7 {
		t.Errorf("saved setting: %v %v", v, ok)
	}
	if _, ok := w.Fact(expr.PlayerSettingClass, 0x00E07F5F, nil, nil); ok {
		t.Errorf("unsaved setting settled")
	}
}
