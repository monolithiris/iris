// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// TestParseModePicksReadsIndexNumberPairs: OW174_MODE_PICKS pins the mode graph's random numbers by table index (s35).
func TestParseModePicksReadsIndexNumberPairs(t *testing.T) {
	got := ParseModePicks(" 0=117940253, 1=0x4A3D0B2 ,bad, 2=x")
	if len(got) != 2 || got[0] != 117940253 || got[1] != 0x4A3D0B2 {
		t.Fatalf("picks %v", got)
	}
}
