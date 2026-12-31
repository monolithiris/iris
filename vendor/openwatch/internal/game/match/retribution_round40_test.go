// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/archives"
)

// Round 40 (docs/RETRIBUTION.md).

// Catches (item 2, live round 38: "boats and gunships move very fast and erratically"): a waypoint stretch's Length is up to
// half its curve and its t runs up to 4.5 times faster in places, so a vehicle paced by them raced and jerked. Paced along the
// curve, no tick's step of any vehicle's way is over its speed by more than 5% (a step across a tight turn is less: the
// chord of the arc; the curve is measured by archives.arcSteps chords).
func TestARetributionVehiclesKeepTheirSpeedAlongTheirWays(t *testing.T) {
	enc := testDeps(t).Encounter
	if enc == nil {
		t.Skip("no encounter data")
	}
	dt := retailQuanta / 1e6
	checked := 0
	for _, pt := range enc.Points {
		for _, s := range pt.Spots {
			if !s.Vehicle() {
				continue
			}
			for _, way := range [][]archives.Segment{s.Path, s.Leave} {
				length := archives.WayLength(way)
				if length == 0 {
					continue
				}
				step := s.Speed * dt
				last, _ := archives.WayAt(way, 0)
				for along := step; along < length-step; along += step {
					at, _ := archives.WayAt(way, along)
					if d := math.Sqrt(sq(at[0]-last[0]) + sq(at[1]-last[1]) + sq(at[2]-last[2])); d > step*1.05 {
						t.Fatalf("spot %d at %.1f of %.1f m: a step of %.3f m, want %.3f", s.Index, along, length, d, step)
					}
					last = at
				}
				checked++
			}
		}
	}
	if checked == 0 {
		t.Fatal("no vehicle way checked")
	}
}
