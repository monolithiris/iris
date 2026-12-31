// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"math"
	"testing"
)

// Catches: the area shapes as the client tests them: the surface of a box
// , a sphere and a capsule is outside, and spheres and capsules
// were read as boxes or not at all.
func TestAreaShapesHoldPointsStrictlyInsideAsTheClientTests(t *testing.T) {
	t.Parallel()
	box := Box{Rotation: [4]float64{0, 0, 0, 1}, Centre: [3]float64{10, 0, 0}, Half: [3]float64{1, 1, 1}}
	ball := Box{Shape: SphereShape, Rotation: [4]float64{0, 0, 0, 1}, Centre: [3]float64{0, 5, 0}, Radius: 2}
	q := math.Sqrt(0.5) // a quarter turn about z: the capsule's own y axis is the world's -x
	pill := Box{Shape: CapsuleShape, Rotation: [4]float64{0, 0, q, q}, Centre: [3]float64{0, 0, 50}, Length: 4, Radius: 1}
	for _, c := range []struct {
		name string
		b    Box
		at   [3]float64
		want bool
	}{
		{"box inside", box, [3]float64{10.999, 0, 0}, true},
		{"box surface", box, [3]float64{11, 0, 0}, false},
		{"box NaN", box, [3]float64{math.NaN(), 0, 0}, false},
		{"sphere inside", ball, [3]float64{0, 6.9, 0}, true},
		{"sphere surface", ball, [3]float64{0, 7, 0}, false},
		{"capsule side", pill, [3]float64{1.9, 0.9, 50}, true},
		{"capsule end", pill, [3]float64{2.9, 0, 50}, true},
		{"capsule past the end's sphere", pill, [3]float64{2.8, 0.8, 50}, false},
		{"capsule beside", pill, [3]float64{0, 1.01, 50}, false},
		{"capsule past its tip", pill, [3]float64{3.01, 0, 50}, false},
	} {
		if got := c.b.Contains(c.at); got != c.want {
			t.Errorf("%s: %v holds = %v, want %v", c.name, c.at, got, c.want)
		}
	}
	// where a segment first enters: the sphere from above at y 7, the capsule along x at its tip, 3 m from the centre
	if tt, ok := ball.SegmentEntry([3]float64{0, 10, 0}, [3]float64{0, 0, 0}); !ok || math.Abs(tt-0.3) > 1e-9 {
		t.Errorf("sphere entry = %v %v, want 0.3", tt, ok)
	}
	if tt, ok := pill.SegmentEntry([3]float64{10, 0, 50}, [3]float64{0, 0, 50}); !ok || math.Abs(tt-0.7) > 1e-9 {
		t.Errorf("capsule entry = %v %v, want 0.7", tt, ok)
	}
	if tt, ok := pill.SegmentEntry([3]float64{0, 5, 50}, [3]float64{0, 0, 50}); !ok || math.Abs(tt-0.8) > 1e-9 {
		t.Errorf("capsule side entry = %v %v, want 0.8", tt, ok)
	}
	if _, ok := pill.SegmentEntry([3]float64{0, 5, 40}, [3]float64{0, 0, 40}); ok {
		t.Error("a segment that passes the capsule enters it")
	}
}

// Catches: the capsule's entry as the client's starts it: a segment that starts inside the capsule's bounding cylinder
// (within the radius of the axis and below half length + radius along it) enters at 0, a cap corner outside the end sphere too,
// where the true capsule says it never enters; a start outside the cylinder casts as before.
func TestCapsuleEntryStartsInsideItsBoundingCylinderAsTheClient(t *testing.T) {
	t.Parallel()
	q := math.Sqrt(0.5) // the capsule's own y axis is the world's -x, its own x the world's y
	pill := Box{Shape: CapsuleShape, Rotation: [4]float64{0, 0, q, q}, Centre: [3]float64{0, 0, 50}, Length: 4, Radius: 1}
	corner := [3]float64{-2.5, 0.9, 50} // own (0.9, 2.5, 0): outside the end sphere at own y 2, inside the cylinder
	if pill.Contains(corner) {
		t.Fatal("the cap corner is inside the capsule")
	}
	if tt, ok := pill.SegmentEntry(corner, [3]float64{-2.5, 10, 50}); !ok || tt != 0 {
		t.Errorf("entry from the cap corner = %v %v, want 0 true", tt, ok)
	}
	// on the cylinder's rim (|y| = h + r, or x^2 + z^2 = r^2) is outside, and a start beside it casts: moving away it never enters
	if _, ok := pill.SegmentEntry([3]float64{-3, 0.5, 50}, [3]float64{-10, 0.5, 50}); ok {
		t.Error("a start on the cylinder's end plane moving away enters")
	}
	if tt, ok := pill.SegmentEntry([3]float64{-2.5, 3, 50}, [3]float64{-2.5, -3, 50}); !ok || math.Abs(tt-(3-math.Sqrt(0.75))/6) > 1e-9 {
		t.Errorf("entry across the end sphere = %v %v, want %v", tt, ok, (3-math.Sqrt(0.75))/6)
	}
}
