// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"math"
	"testing"
)

// Catches: the entries of a box and a sphere as the client's and give them, and an area's entry
// as takes it (the least t over its shapes, not the highest point).
func TestAreaEntryIsTheFirstShapeEnteredAsTheClient(t *testing.T) {
	t.Parallel()
	turn := [4]float64{0, 0, 0, 1}
	low := Box{Rotation: turn, Centre: [3]float64{0, 0, 0}, Half: [3]float64{1, 3, 1}}
	high := Box{Rotation: turn, Centre: [3]float64{5, 3, 0}, Half: [3]float64{1, 1, 1}}
	// from (-5, 0, 0) to (10, 4.5, 0): the low box is entered first (t 4/15, y 1.2), the high box later and higher (t 0.6, y 2.7)
	from, to := [3]float64{-5, 0, 0}, [3]float64{10, 4.5, 0}
	tt, ok := AreaEntry([]Box{high, low}, from, to)
	if !ok || math.Abs(tt-4.0/15) > 1e-9 {
		t.Errorf("area entry = %v %v, want the low box's 4/15", tt, ok)
	}
	if _, ok := AreaEntry(nil, from, to); ok {
		t.Error("an area with no shapes is entered")
	}
	// box: a direction part under FLT_EPSILON is parallel, the start on the slab's surface is in it (-h <= a <= h)
	if tt, ok := low.SegmentEntry([3]float64{-3, 3, 0}, [3]float64{3, 3 + 1e-8, 0}); !ok || math.Abs(tt-1.0/3) > 1e-9 {
		t.Errorf("box entry along its top face = %v %v, want 1/3", tt, ok)
	}
	if _, ok := low.SegmentEntry([3]float64{-3, 3.0001, 0}, [3]float64{3, 3.0001, 0}); ok {
		t.Error("a box entered by a segment above it")
	}
	if _, ok := low.SegmentEntry([3]float64{-10, 0, 0}, [3]float64{-2, 0, 0}); ok {
		t.Error("a box entered past the segment's end")
	}
	ball := Box{Shape: SphereShape, Rotation: turn, Centre: [3]float64{0, 0, 0}, Radius: 2}
	for _, c := range []struct {
		name     string
		from, to [3]float64
		want     float64
		in       bool
	}{
		{"start inside", [3]float64{1, 0, 0}, [3]float64{9, 0, 0}, 0, true},
		{"through", [3]float64{-4, 0, 0}, [3]float64{4, 0, 0}, 0.25, true},
		{"end inside", [3]float64{-4, 0, 0}, [3]float64{0, 0, 0}, 0.5, true},
		{"start on the surface, going out", [3]float64{2, 0, 0}, [3]float64{6, 0, 0}, 0, false},
		{"tangent", [3]float64{-4, 2, 0}, [3]float64{4, 2, 0}, 0, false},
		{"away", [3]float64{4, 0, 0}, [3]float64{8, 0, 0}, 0, false},
		{"stops short", [3]float64{-8, 0, 0}, [3]float64{-3, 0, 0}, 0, false},
	} {
		tt, in := ball.SegmentEntry(c.from, c.to)
		if in != c.in || in && math.Abs(tt-c.want) > 1e-9 {
			t.Errorf("sphere %s: %v %v, want %v %v", c.name, tt, in, c.want, c.in)
		}
	}
}
