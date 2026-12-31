// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import (
	"math"
	"testing"
)

// wallZ is a wall facing -z.
func wallZ(z float32) *MeshShape {
	v := []V3{{-10, -1, z}, {10, -1, z}, {10, 10, z}, {-10, 10, z}}
	return NewMeshShape(v, []MeshRecord{{0, 2, 1, 3, -1, -1, 1, 0, 0}, {0, 3, 2, -1, -1, 1, 1, 0, 1}}, 0xFFFF, nil, V3{1, 1, 1})
}

func near(t *testing.T, name string, got, want, delta float64) {
	t.Helper()
	if math.Abs(got-want) > delta {
		t.Errorf("%s = %v, want %v +- %v", name, got, want, delta)
	}
}

// Catches: a teammate's contact that stops the body or clips its velocity like an enemy's, or a push that is not bounded by
// the soft speed times the step (the separation of one step is dt, not the whole overlap).
func TestFriendlyContactSeparatesWithoutStoppingVelocity(t *testing.T) {
	for _, dt := range []float64{.004, .016, .032} {
		b := NewCharacterBody(.5, 1.5, nil, 0x18)
		b.Teleport(V3{})
		b.SetObstacles([]Obstacle{{A: V3{0, .5, .25}, B: V3{0, 1.5, .25}, Radius: .5, Mask: 0x18, Friendly: true}})
		r := b.Move(V3{}, dt, 20, true)
		near(t, "separation", float64(r.Position[2]), -float64(float32(dt)), 1e-6)
		if !r.Touching || len(r.Planes) != 0 {
			t.Fatalf("soft contact returned blocking planes: %+v", r)
		}
		if got := ClipVelocity(V3{0, 0, 5.5}, r.Planes); got != (V3{0, 0, 5.5}) {
			t.Fatalf("friendly contact clipped velocity: %v", got)
		}
		for i := 0; i < 300; i++ {
			r = b.Move(V3{}, dt, 20, true)
		}
		near(t, "resting gap", .25-float64(r.Position[2]), 1-float64(slop), 2e-5)
	}
}

// Catches: a teammate that blocks a walk through it.
func TestFriendlyContactAllowsWalkingThrough(t *testing.T) {
	b := NewCharacterBody(.5, 1.5, nil, 0x18)
	b.Teleport(V3{})
	b.SetObstacles([]Obstacle{{A: V3{0, .5, 2}, B: V3{0, 1.5, 2}, Radius: .5, Mask: 0x18, Friendly: true}})
	for i := 0; i < 80; i++ {
		b.Move(V3{0, 0, .088}, .016, 20, true)
	}
	if b.Position()[2] <= 3 {
		t.Fatalf("teammate blocked walking: %v", b.Position())
	}
}

// Catches: a teammate's soft push that carries the body through a map wall.
func TestFriendlySeparationCannotPushThroughAMapWall(t *testing.T) {
	w := NewStaticWorld([]*StaticShape{NewStaticShape(wallZ(1), nil, 0)})
	b := NewCharacterBody(.5, 1.5, w, 1)
	b.Teleport(V3{0, 0, .49})
	b.SetObstacles([]Obstacle{{A: V3{0, .5, 0}, B: V3{0, 1.5, 0}, Radius: .5, Mask: 1, Friendly: true}})
	for i := 0; i < 100; i++ {
		b.Move(V3{}, .016, 20, true)
	}
	if math.IsNaN(float64(b.Position()[2])) || b.Position()[2] > .506 {
		t.Fatalf("soft push crossed wall: %v", b.Position())
	}
}

// Catches: the soft rule applied to an enemy: its body must stay solid and stop a walk through it.
func TestAnEnemyContactStaysSolid(t *testing.T) {
	b := NewCharacterBody(.5, 1.5, nil, 0x18)
	b.Teleport(V3{})
	b.SetObstacles([]Obstacle{{A: V3{0, .5, 2}, B: V3{0, 1.5, 2}, Radius: .5, Mask: 0x18}})
	for i := 0; i < 80; i++ {
		b.Move(V3{0, 0, .088}, .016, 20, true)
	}
	if b.Position()[2] > 1.1 {
		t.Fatalf("an enemy did not block the walk: %v", b.Position())
	}
}
