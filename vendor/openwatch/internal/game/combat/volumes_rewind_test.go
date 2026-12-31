// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"
	"math/rand"
	"testing"
)

// Catches: a shot's rewind that moves a body's place and leaves its facing and pose at the shot's arrival: the client's ring sample
// blends the whole movement state, and the shooter saw the crit on the side and at the height of that moment.
func TestARewoundBodyHasTheFacingAndTheVolumesOfTheViewTime(t *testing.T) {
	standing := []Volume{{A: Vec{0, 1.6, 0.5}, B: Vec{0, 1.6, 0.5}, Radius: 0.2, Head: true}}
	crouched := []Volume{{A: Vec{0, 1, 0.5}, B: Vec{0, 1, 0.5}, Radius: 0.2, Head: true}}
	c := &Combat{history: map[uint32][]historyEntry{7: {
		{tick: 10, feet: Vec{0, 0, 0}, yaw: 0, volumes: standing},
		{tick: 11, feet: Vec{1, 0, 0}, yaw: math.Pi / 2, volumes: crouched},
	}}}
	now := Target{Entity: 7, Yaw: math.Pi, Volumes: nil}
	early := c.seen(now, 10.25)
	if math.Abs(early.Yaw-math.Pi/8) > 1e-9 || len(early.Volumes) != 1 || early.Volumes[0].A[1] != 1.6 || early.Feet[0] != 0.25 {
		t.Errorf("at 10.25: yaw %v volumes %+v feet %v", early.Yaw, early.Volumes, early.Feet)
	}
	late := c.seen(now, 10.75)
	if math.Abs(late.Yaw-3*math.Pi/8) > 1e-9 || late.Volumes[0].A[1] != 1 {
		t.Errorf("at 10.75: yaw %v volumes %+v", late.Yaw, late.Volumes)
	}
	// across the turn's wrap, the short way round
	c.history[7][0].yaw, c.history[7][1].yaw = 3, -3
	if y := c.seen(now, 10.5).Yaw; math.Abs(math.Abs(y)-(3+(2*math.Pi-6)/2)) > 1e-9 {
		t.Errorf("the middle of a turn across the wrap: %v", y)
	}
}

// Catches: the impact model's hull and mesh volumes read and not met (Ball's hull, the six meshes of 0x2593).
func TestAHullAndAMeshVolumeAreMetWhereTheyAre(t *testing.T) {
	cube := [][4]float64{{1, 0, 0, 1}, {-1, 0, 0, 1}, {0, 1, 0, 2}, {0, -1, 0, 0}, {0, 0, 1, 1}, {0, 0, -1, 1}}
	hull := Target{Volumes: []Volume{{Planes: cube, Head: true}}}
	if d, head, ok := hull.Trace(Vec{0, 1, -5}, Vec{0, 0, 1}, 30); !ok || !head || math.Abs(d-4) > 1e-9 {
		t.Errorf("the hull from ahead: %v %v %v", d, head, ok)
	}
	if _, _, ok := hull.Trace(Vec{3, 1, -5}, Vec{0, 0, 1}, 30); ok {
		t.Errorf("a ray past the hull met it")
	}
	if d, _, ok := hull.TraceGrown(Vec{1.2, 1, -5}, Vec{0, 0, 1}, 30, 0.5); !ok || d > 4 {
		t.Errorf("the grown hull: %v %v", d, ok)
	}
	if g := hull.Gap(Vec{3, 1, 0}); math.Abs(g-2) > 1e-9 {
		t.Errorf("the gap to the hull: %v", g)
	}
	mesh := Target{Yaw: math.Pi / 2, Feet: Vec{0, 0, 0}, Volumes: []Volume{{Vertices: []Vec{{-1, 0, 1}, {1, 0, 1}, {0, 2, 1}}, Triangles: [][3]int32{{0, 1, 2}}}}}
	// at yaw 90 degrees the body's front is world +x
	if d, _, ok := mesh.Trace(Vec{5, 0.5, 0}, Vec{-1, 0, 0}, 30); !ok || math.Abs(d-4) > 1e-6 {
		t.Errorf("the mesh from its front: %v %v", d, ok)
	}
	if _, _, ok := mesh.Trace(Vec{5, 3, 0}, Vec{-1, 0, 0}, 30); ok {
		t.Errorf("a ray over the mesh met it")
	}
}

// Catches: the ball round a mesh's corners (passesMesh) keeping a grown cast from a mesh it meets within its reach.
func TestTheBallRoundAMeshKeepsNoCastFromIt(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	point := func(span float64) Vec {
		return Vec{(r.Float64() - 0.5) * span, (r.Float64() - 0.5) * span, (r.Float64() - 0.5) * span}
	}
	met, passed := 0, 0
	for range 20000 {
		at := point(6)
		vertices := make([]Vec, 5)
		for i := range vertices {
			p := point(3)
			vertices[i] = Vec{at[0] + p[0], at[1] + p[1], at[2] + p[2]}
		}
		triangles := [][3]int32{{0, 1, 2}, {1, 2, 3}, {2, 3, 4}}
		origin, reach, grow := point(12), r.Float64()*8, 0.01+r.Float64()*0.6
		direction := point(2)
		if r.Intn(2) == 0 { // past the mesh, most often close
			direction = Vec{at[0] - origin[0] + direction[0]*2, at[1] - origin[1] + direction[1]*2, at[2] - origin[2] + direction[2]*2}
		}
		l := math.Sqrt(dot(direction, direction))
		direction = Vec{direction[0] / l, direction[1] / l, direction[2] / l}
		d, hit := rayMeshGrown(origin, direction, vertices, triangles, grow)
		hit = hit && d <= reach
		passes := passesMesh(origin, direction, vertices, reach, grow)
		if hit && passes {
			t.Fatalf("a cast from %v along %v of %v, grown %v, meets the mesh %v at %v and was kept from it", origin, direction, reach, grow, vertices, d)
		}
		if hit {
			met++
		}
		if passes {
			passed++
		}
	}
	if met < 1000 || passed < 1000 {
		t.Fatalf("%d casts met and %d passed: the test tries too few of one kind", met, passed)
	}
}
