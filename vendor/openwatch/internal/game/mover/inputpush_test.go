// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"
)

func pnear(a, b float64) bool { return math.Abs(a-b) < 1e-5 }

// TestPushSumWalksAsTheUpdate checks 's walk: strength times the normalised direction, a keep-false state replaces
// the sum, a keep-true one adds to it, a zero direction is (0, 0, 1), the sum is held to length 1 and strength to 0..1.
func TestPushSumWalksAsTheUpdate(t *testing.T) {
	t.Parallel()
	v, keep := PushSum([][3]float64{{3, 0, 4}}, []float64{0.5}, []bool{false})
	if !pnear(v[0], 0.3) || !pnear(v[2], 0.4) || keep {
		t.Fatalf("one state: %v %v", v, keep)
	}
	v, keep = PushSum([][3]float64{{1, 0, 0}, {0, 0, 1}}, []float64{1, 1}, []bool{true, false})
	if v != [3]float64{0, 0, 1} || keep {
		t.Fatalf("keep then replace: %v %v", v, keep)
	}
	v, keep = PushSum([][3]float64{{0, 0, 1}, {1, 0, 0}}, []float64{1, 1}, []bool{false, true})
	if !pnear(v[0], math.Sqrt(0.5)) || !pnear(v[2], math.Sqrt(0.5)) || !keep {
		t.Fatalf("replace then add, capped: %v %v", v, keep)
	}
	v, _ = PushSum([][3]float64{{0, 0, 0}}, []float64{7}, []bool{false})
	if v != [3]float64{0, 0, 1} {
		t.Fatalf("zero direction, strength held to 1: %v", v)
	}
}

// TestInputPushRewritesThrottles checks /: only the stamped frame is rewritten, the push turns into the body
// frame by facing - push, sized by its length, and keep adds the own throttles held to length 1.
func TestInputPushRewritesThrottles(t *testing.T) {
	t.Parallel()
	m := &Mover{}
	m.SetInputPush(InputPush{Frame: 5, Vec: [3]float64{0, 0, 0.5}})
	if r, f := m.pushedThrottles(0.2, -1, 4); r != 0.2 || f != -1 {
		t.Fatalf("other frame rewritten: %v %v", r, f)
	}
	if r, f := m.pushedThrottles(0.2, -1, 5); !pnear(r, 0) || !pnear(f, 0.5) {
		t.Fatalf("push along the facing: %v %v", r, f)
	}
	m.SetInputPush(InputPush{Frame: 6, Vec: [3]float64{1, 0, 0}})
	if r, f := m.pushedThrottles(0, 0, 6); !pnear(r, -1) || !pnear(f, 0) {
		t.Fatalf("push across the facing (yaw 0, sin(0 - atan2(1, 0)) = -1): %v %v", r, f)
	}
	m.SetInputPush(InputPush{Frame: 7, Vec: [3]float64{0, 0, 0.25}, Keep: true})
	if r, f := m.pushedThrottles(1, 1, 7); !pnear(r, math.Sqrt(0.5)) || !pnear(f, 0.25+math.Sqrt(0.5)) {
		t.Fatalf("keep adds own held to 1: %v %v", r, f)
	}
}
