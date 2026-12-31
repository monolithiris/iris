// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import (
	"math"
	"testing"
)

// Catches: Gap measuring to anything but the closest point of the shape (a corner, a centre, the box round it).
func TestGapIsTheDistanceToTheClosestPointOfTheShape(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		shape *StaticShape
		at    V3
		want  float32
	}{
		{"FloorFromAbove", NewStaticShape(slabY(1, true), nil, 0), V3{3, 2.5, -4}, 1.5},
		{"CapsuleFromTheSide", NewStaticShape(&Capsule{A: V3{0, 0, 0}, B: V3{0, 2, 0}, Radius: 0.5}, nil, 0), V3{2, 1, 0}, 1.5},
		{"SphereFromAbove", NewStaticShape(&Sphere{Centre: V3{1, 1, 1}, Radius: 0.25}, nil, 0), V3{1, 2, 1}, 0.75},
		{"MovedCapsuleEnd", NewStaticShape(&Capsule{A: V3{0, 0, 0}, B: V3{0, 2, 0}, Radius: 0.5}, &Body{T: V3{10, 0, 0}, Q: BodyTurn(Quat{0, 0, 0, 1})}, 0),
			V3{10, 4, 0}, 1.5},
	} {
		got, in := Gap(c.shape, c.at, 2)
		if math.Abs(float64(got-c.want)) > 1e-4 || !in {
			t.Errorf("%s: gap %v (within 2: %v), want %v", c.name, got, in, c.want)
		}
		if _, in := Gap(c.shape, c.at, c.want-0.01); in {
			t.Errorf("%s: within %v, under its gap %v", c.name, c.want-0.01, c.want)
		}
	}
}
