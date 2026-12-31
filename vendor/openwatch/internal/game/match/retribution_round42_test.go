// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/archives"
)

// Round 42 (docs/RETRIBUTION.md).

// Catches (live round 41: the gunships and boats "freak out going back and forth" and look too fast): a waypoint stretch was
// read as At + C t + B t^2 + A t^3, whose curve meets both ends but runs up to twice the stretch's Length and doubles back.
// Read as At + B t + A t^2 + C t^3, every stretch of every vehicle's way is its Length within 6%.
func TestARetributionVehicleWaysAreTheirStretchesLength(t *testing.T) {
	enc := testDeps(t).Encounter
	if enc == nil {
		t.Skip("no encounter data")
	}
	checked := 0
	for _, pt := range enc.Points {
		for _, s := range pt.Spots {
			if !s.Vehicle() {
				continue
			}
			for _, way := range [][]archives.Segment{s.Path, s.Leave} {
				for i, seg := range way {
					got := archives.WayLength([]archives.Segment{seg})
					if math.Abs(got-seg.Length) > 0.06*seg.Length {
						t.Fatalf("spot %d stretch %d: its curve is %.1f m, its Length %.1f m", s.Index, i, got, seg.Length)
					}
					checked++
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no stretch checked")
	}
}
