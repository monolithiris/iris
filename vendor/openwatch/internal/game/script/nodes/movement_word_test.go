// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import "testing"

// TestTrackMovementBit12IsClimbEntry: sets bit 12 when the climb block is hung and its entry identifier (dword
// +0x18, client reader) is not 0, whatever the status (vq23).
func TestTrackMovementBit12IsClimbEntry(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		m    Movement
		want bool
	}{
		{"no block", Movement{ClimbEntry: 7}, false},
		{"hung, no entry", Movement{ClimbHung: true, Climb: 4}, false},
		{"hung, entry, searching", Movement{ClimbHung: true, Climb: 1, ClimbEntry: 0x1234}, true},
		{"hung, entry, climbing", Movement{ClimbHung: true, Climb: 4, ClimbEntry: 0x1234}, true},
	}
	for _, c := range cases {
		if got := c.m.Word()>>bitWallEntity&1 != 0; got != c.want {
			t.Errorf("%s: bit 12 = %v, want %v (word %#x)", c.name, got, c.want, c.m.Word())
		}
	}
}
