// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/stu/stuname"
)

// constNum and constFlag evaluate a constant config var (its m_value) as the tests' evaluator.
func constNum(cfg any, def float64) float64 {
	o, ok := cfg.(data.Object)
	if !ok || o["m_value"] == nil {
		return def
	}
	return data.Float(o["m_value"])
}

func constFlag(cfg any) bool { return constNum(cfg, 0) != 0 }

// TestAWallBounceLeavesAsTheBounceBlockSays reads real bounce blocks (graph 0x22B n31: count 100, restitution 0.5,
// friction 300, scale 0.75; 0x16DA n36: 10, 0.1, friction 300, across 800, up 800; 0x16C5 n3: 100, 0.15, across 500, up
// 1000; 0x14FD n18: 50, 0.2, across keep 0.2, up keep 0.2) and bounces shots off a floor and a 45-degree slope: the speed
// into the wall comes back out times the restitution, the along-the-wall speed loses k*0.016 per loss term and is scaled by
// the keep terms. Fails without the bounce response (a bounce left the projectile resting).
func TestAWallBounceLeavesAsTheBounceBlockSays(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	block := func(index, pos int) *Bounce {
		for _, n := range store.Graph(index).Nodes {
			if b, ok := n.Field(stuname.M_projectileRicochet).(data.Object); ok && n.Pos == pos {
				return bounceOf(b, constNum, constFlag)
			}
		}
		t.Fatalf("graph 0x%X n%d has no bounce block", index, pos)
		return nil
	}
	floor := Vec{0, 1, 0}
	s := math.Sqrt(0.5)
	slope, uphill := Vec{0, s, -s}, Vec{0, s, s} // the slope's normal and its uphill direction
	into := func(along, in float64) Vec { return plus(scaled(uphill, along), scaled(slope, -in)) }
	near := func(a, b Vec) bool {
		for i := range a {
			if math.Abs(a[i]-b[i]) > 1e-9 {
				return false
			}
		}
		return true
	}
	for _, c := range []struct {
		name       string
		index, pos int
		max        int
		n, in, out Vec
	}{
		{"0x22B n31 friction then scale", 0x22B, 31, 100, floor, Vec{10, -10, 0}, Vec{(10 - 300*0.016) * 0.75, 5, 0}},
		{"0x22B n31 slow along", 0x22B, 31, 100, floor, Vec{4, -10, 0}, Vec{0, 5, 0}},
		{"0x16DA n36 friction then across", 0x16DA, 36, 10, floor, Vec{0, -20, 30}, Vec{0, 2, 30 - 300*0.016 - 800*0.016}},
		{"0x16C5 n3 uphill", 0x16C5, 3, 100, slope, into(20, 10), into(20-1000*0.016, -0.15*10)},
		{"0x16C5 n3 leaving", 0x16C5, 3, 100, floor, Vec{3, 8, 0}, Vec{3, 8, 0}},
		{"0x14FD n18 across keep", 0x14FD, 18, 50, floor, Vec{5, -10, 0}, Vec{1, 2, 0}},
		{"0x14FD n18 up keep", 0x14FD, 18, 50, slope, into(20, 10), into(4, -2)},
	} {
		b := block(c.index, c.pos)
		if b.Max != c.max {
			t.Errorf("%s: count %d, want %d", c.name, b.Max, c.max)
		}
		if got := b.response(c.in, c.n); !near(got, c.out) {
			t.Errorf("%s: %v bounces to %v, want %v", c.name, c.in, got, c.out)
		}
	}
}
