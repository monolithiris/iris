// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import "testing"

// A body whose records trail its kept places by the shown lag (match.Player.shownAt, OW174_SHOWN_DELAY) is tested where the record
// of the view tick drew it: the place kept lag ticks before. Catches: a dash (20 m/s, 0.64 m in 2 ticks, past seenDrift) tested
// 2 ticks ahead of where the shooter's client drew it, as the kept place of the view tick.
func TestAHitTestReadsABodyByItsShownLag(t *testing.T) {
	history := map[uint32][]historyEntry{7: {
		{tick: 98, feet: Vec{0, 0, 0}},
		{tick: 99, feet: Vec{0.32, 0, 0}},
		{tick: 100, feet: Vec{0.64, 0, 0}},
	}}
	target := Target{Entity: 7, Feet: Vec{0.64, 0, 0}}
	for _, c := range []struct {
		name string
		lag  func(Combatant, uint32) int
		want Vec
	}{
		{"no lag", nil, Vec{0.64, 0, 0}},
		{"a 2-tick lag", func(Combatant, uint32) int { return 2 }, Vec{0, 0, 0}},
		{"another entity's lag", func(_ Combatant, e uint32) int { return map[uint32]int{8: 2}[e] }, Vec{0.64, 0, 0}},
	} {
		cb := &Combat{history: history, cfg: Config{ShownLag: c.lag}}
		if got := cb.seenBy(nil, target, 100).Feet; got != c.want {
			t.Errorf("%s: tested at %v, want %v", c.name, got, c.want)
		}
	}
}
