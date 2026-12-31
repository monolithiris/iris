// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Whole Hog's volley (graph 01C6 node 33, a hitscan of 16 pellets) is a ring model: rings 0/1, 0.5/5 and 1/10, S 20 and J 2
// degrees, a random start and the aspect m_spreadRatio 0.1, which the client's evaluator
// applies by squeezing the up-and-down part of each pellet to a tenth: a flat fan about 18 degrees to each side. At 6 m, aimed
// level at a body 1.2 m wide (the slab test target: |x| < 0.6 m, from 1.6 m below the aim to 0.4 m above), the geometry gives
// 1 (the aim) + 5 * 0.433 (the 9-degree ring's share within 0.6 m: |cos| < 0.63) + 10 * 0.199 (the 18-degree ring's: |cos| <
// 0.308) = 5.2 pellets a shot on average over the random start; every pellet stays within 0.3 m of the aim's height.
// Catches: a player's ring volley laid as a round cone without the aspect (about 3 of 16 on the slab, pellets up to 1.95 m
// above and below the aim), the sweep's 28 per tick = 4 of 16 (os3).
func TestAWholeHogShotLaysAFlatFanOfItsAspect(t *testing.T) {
	t.Parallel()
	g := scripttest.Graphs(t).Graph(0x01C6)
	if g == nil {
		t.Fatal("no graph 01C6")
	}
	node := g.Node(33)
	names := scripttest.Names()
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: names})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	state := inst.NodeState(node)
	if n := int(field(state, "m_numProjectilesPerShot", 1)); n != 16 {
		t.Fatalf("node 33 fires %d pellets, want 16", n)
	}
	combat := &Combat{cfg: Config{Names: names}}
	aim := Vec{0, 0, 1}
	const dist, seeds = 6.0, 64
	total := 0
	for counter := range seeds {
		state.Counter = counter
		rays := combat.shotRays(state, aim, 16, 0)
		for k, r := range rays {
			x, y := r[0]/r[2]*dist, r[1]/r[2]*dist
			if math.Abs(y) > 0.3 {
				t.Fatalf("seed counter %d: pellet %d is %.2f m off the aim's height at 6 m", counter, k, y)
			}
			if math.Abs(x) < 0.6 && y > -1.6 && y < 0.4 {
				total++
			}
		}
	}
	if mean := float64(total) / seeds; math.Abs(mean-5.2) > 0.6 {
		t.Errorf("%.2f pellets a shot on the slab at 6 m, want the geometry's 5.2", mean)
	}
}
