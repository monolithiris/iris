// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"
)

func TestSeenAtKeepsTheLinearSearchSample(t *testing.T) {
	t.Parallel()
	for size := 1; size <= 2*History; size++ {
		history := make([]historyEntry, size)
		for i := range history {
			// Pairs of equal ticks carry distinct poses, and some ticks are missing.
			history[i] = historyEntry{tick: 100 + 3*(i/2), feet: Vec{float64(i), 2, 3}}
		}
		c := &Combat{history: map[uint32][]historyEntry{7: history}}
		kept := history[max(0, len(history)-History):]
		check := func(at float64) {
			var before, after *historyEntry
			for i := range kept {
				if float64(kept[i].tick) <= at {
					before = &kept[i]
				} else {
					after = &kept[i]
					break
				}
			}
			if before == nil {
				before = after
			}
			want := before.feet[0]
			if after != nil && after != before {
				span := float64(after.tick - before.tick)
				want += (after.feet[0] - want) * ((at - float64(before.tick)) / span)
			}
			got := c.seenAt(Target{Entity: 7}, at).Feet[0]
			if math.Float64bits(got) != math.Float64bits(want) {
				t.Fatalf("%d samples at %v: x = %v, linear search gives %v", size, at, got, want)
			}
		}
		for tick := 99; tick <= history[len(history)-1].tick+1; tick++ {
			check(float64(tick))
			check(float64(tick) + 0.25)
		}
		check(math.Inf(-1))
		check(math.Inf(1))
		check(math.NaN())
	}
}

func BenchmarkSeenAt(b *testing.B) {
	c := &Combat{history: make(map[uint32][]historyEntry)}
	var targets [12]Target
	for i := range targets {
		t := Target{Entity: uint32(i + 1), Height: 1.8, Radius: 0.4}
		targets[i] = t
		history := make([]historyEntry, 2*History)
		for j := range history {
			history[j] = historyEntry{tick: 1000 + j, feet: Vec{float64(j) * 0.1, 0, float64(i) * 3}, height: 1.8, eye: 1.6}
		}
		c.history[t.Entity] = history
	}
	for _, tc := range []struct {
		name  string
		ticks [8]float64
	}{
		{"recent", [8]float64{1127, 1127.5, 1126, 1125.5, 1124, 1123.75, 1119.5, 1114}},
		{"varied", [8]float64{1127, 1122.25, 1104, 1098.5, 1070.5, 1063, 1040, 1000}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				at := tc.ticks[i&7]
				for _, target := range targets {
					c.seenAt(target, at)
				}
			}
		})
	}
}
