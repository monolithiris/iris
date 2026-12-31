// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import "testing"

// The client's ground parent rule asks for the carry marker and one of the components 0x27, 0x1B, 0x62, and not
// for a movement: a static definition with the marker and STUUnsynchronizedMoverComponent (P) carries, the marker alone (the physics props 0x4D4,
// 0x2B09: C with R) or a door without the marker (V alone) does not.
func TestTableCarriesFollowsTheClientsGroundRule(t *testing.T) {
	t.Parallel()
	tab := &Table{flags: map[uint64]string{}}
	cases := []struct {
		flags string
		want  bool
	}{
		{"MSTCP", true}, // 0x15E6: statescript, target tags, the marker and STUUnsynchronizedMoverComponent, no movement
		{"MCP", true},   // 0x197D
		{"MVSC", true},  // the lifts 0x3C40
		{"MIC", true},   // a mirrored idle prop with the marker
		{"MRCK", false}, // 0x4D4: a physics prop with the marker only
		{"MVS", false},  // a spawn door: movement, no marker
		{"MP", false},   // STUUnsynchronizedMoverComponent without the marker
	}
	for i, c := range cases {
		d := uint64(0x0400000000000000 | i + 1)
		tab.PutFlags(d, c.flags)
		if got := tab.Carries(d); got != c.want {
			t.Errorf("flags %q: carries %v, want %v", c.flags, got, c.want)
		}
	}
}
