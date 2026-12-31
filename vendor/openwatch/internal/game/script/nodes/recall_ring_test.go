// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"
	"testing"
)

// The rewinder's entry is the ring's entry back seconds before the newest at the keeper's rate: Tracer's keeper
// samples at 10 a second (0x1A n5 m_samplesPerSec), so 3 s back is the entry 30 before the newest, and a ring shorter than that
// gives its oldest. The mover's fitted rule went back 3 s of command frames plus 4.5 frames along a per-frame trail.
func TestTheRewindEntryIsTheRingEntryBackSecondsTimesTheRate(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		n          int
		back, rate float64
		want       int
	}{
		{101, 3, 10, 70}, {101, 0.04, 10, 100}, {101, 0.05, 10, 100}, {101, 0.06, 10, 99}, {20, 3, 10, 0}, {0, 3, 10, -1},
		{101, -1, 10, 100},
	} {
		if got := ringIndex(c.n, c.back, c.rate); got != c.want {
			t.Errorf("ringIndex(%d, %v, %v) = %d, want %d", c.n, c.back, c.rate, got, c.want)
		}
	}
}

// The keeper's samples keep its rate on average: the due time moves on from where it was, not from the sample's
// time, so 16 ms command frames sample 10 times a second, not every 112 ms.
func TestTheKeeperDueTimeMovesOnFromWhereItWas(t *testing.T) {
	t.Parallel()
	due, n := 0, 0
	for now := 0; now < 1000; now += 16 {
		if now >= due {
			n++
			due += 100
		}
	}
	if n != 10 {
		t.Fatalf("%d samples in a second, want 10", n)
	}
}

// TestRecallLookbackMillimetres measures the place a 3 s rewind lands on, walking 5.5 m/s in a straight line at 16 ms frames:
// the stock entry (10 Hz ring, ringIndex) against the fitted per-frame rule it replaced (3 s / dt + 1 + 3.5 frames, lerped).
func TestRecallLookbackMillimetres(t *testing.T) {
	t.Parallel()
	const dt, speed = 0.016, 5.5
	var worst, sum float64
	runs := 0
	for start := 400; start < 500; start++ {
		var ring []float64
		due := 0
		var trail []float64
		for f := 0; f <= start; f++ {
			x := speed * dt * float64(f)
			now := f * 16
			if now >= due {
				ring = append(ring, x)
				due += 100
			}
			trail = append(trail, x)
		}
		stock := ring[ringIndex(len(ring), 3, 10)]
		back := 3/dt + 1 + 3.5
		fi := math.Max(float64(len(trail)-1)-back, 0)
		i0 := int(fi)
		fitted := trail[i0] + (trail[i0+1]-trail[i0])*(fi-float64(i0))
		d := math.Abs(stock-fitted) * 1000
		worst, sum, runs = math.Max(worst, d), sum+d, runs+1
	}
	t.Logf("fitted vs stock lookback: mean %.0f mm, worst %.0f mm over %d phases", sum/float64(runs), worst, runs)
}
