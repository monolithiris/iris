// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"math/rand/v2"
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
)

// Round 36 (docs/RETRIBUTION.md).

// Guards (item 1, latency): the standing objects' index (standingLayer's cells) answers every ray as the scan of all of them
// did: rays of the way search's and the field's kinds (short and level, straight down) and long ones across the map, over the
// breach's own objects.
func TestStandingLayerIndexAnswersAsTheScan(t *testing.T) {
	if testing.Short() {
		t.Skip("reads the map's collision")
	}
	a, _ := collisionBench(t, guidname.CardRetributionStoryNormal)
	var solids []solid
	for i := range a.m.solids {
		if s := &a.m.solids[i]; s.runner == nil && s.route == nil && !s.broken {
			solids = append(solids, solid{body: s.body, low: s.low, high: s.high})
		}
	}
	if len(solids) < 100 {
		t.Fatalf("%d standing objects", len(solids))
	}
	l := newStandingLayer(solids)
	scan := func(origin, direction [3]float64, length float64) (float64, bool) {
		best, found := 0.0, false
		for i := range solids {
			if !solids[i].mayHit(origin, direction, length) {
				continue
			}
			if d, _, ok := solids[i].body.Ray(origin, direction, length, collision.Mover); ok && (!found || d < best) {
				best, found = d, true
			}
		}
		return best, found
	}
	rng := rand.New(rand.NewPCG(1, 2))
	hits := 0
	for i := 0; i < 20000; i++ {
		s := solids[rng.IntN(len(solids))]
		origin := [3]float64{s.low[0] + rng.Float64()*(s.high[0]-s.low[0]) + rng.NormFloat64()*3, s.low[1] + rng.Float64()*2,
			s.low[2] + rng.Float64()*(s.high[2]-s.low[2]) + rng.NormFloat64()*3}
		var direction [3]float64
		length := 0.0
		switch i % 3 {
		case 0: // level and short
			yaw := rng.Float64() * 2 * math.Pi
			direction, length = [3]float64{math.Sin(yaw), 0, math.Cos(yaw)}, 0.5+rng.Float64()*2
		case 1: // down
			direction, length = [3]float64{0, -1, 0}, 3+rng.Float64()*10
		default: // anywhere, far
			d := [3]float64{rng.NormFloat64(), rng.NormFloat64() * 0.3, rng.NormFloat64()}
			n := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
			direction, length = [3]float64{d[0] / n, d[1] / n, d[2] / n}, 10+rng.Float64()*80
		}
		want, wantOK := scan(origin, direction, length)
		got, _, gotOK := l.Ray(origin, direction, length, collision.Mover)
		if wantOK != gotOK || math.Abs(want-got) > 1e-9 {
			t.Fatalf("ray %d from %v along %v for %.1f m: index %.3f %v, scan %.3f %v", i, origin, direction, length, got, gotOK,
				want, wantOK)
		}
		if wantOK {
			hits++
		}
	}
	if hits < 1000 {
		t.Fatalf("only %d of the rays met an object", hits)
	}
}
