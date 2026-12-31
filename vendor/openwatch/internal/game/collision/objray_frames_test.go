// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"math"
	"testing"

	"openwatch/internal/game/props"
)

// Catches: a shape held in its node's frame (ObjectBody.Frames, an idle loop's solid) met where the shape's own points say, not
// where the node has it: a rider's ground probe on Volskaya's bobbing pit platforms met the deck at its mean height.
func TestARayMeetsAShapeWhereItsNodeFrameHasIt(t *testing.T) {
	t.Parallel()
	box := props.BoxMesh(props.Vec{-1, -0.1, -1}, props.Vec{1, 0, 1}, Shots|Mover)
	half := float32(math.Sqrt(0.5))
	tilted := props.Frame{T: props.Vec{0, 0.5, 0}, Q: props.Quat{half, 0, 0, half}} // up 0.5 m, turned 90 degrees about x
	for _, c := range []struct {
		name   string
		frame  *props.Frame
		want   float64 // the hit's height
		normal [3]float64
	}{
		{"no frame", nil, 0, [3]float64{0, 1, 0}},
		{"raised", &props.Frame{T: props.Vec{0, 0.5, 0}, Q: props.Quat{0, 0, 0, 1}}, 0.5, [3]float64{0, 1, 0}},
		{"raised and turned", &tilted, 1.5, [3]float64{0, 1, 0}}, // the box's -z face (z = -1) turned up to y = 1, then raised
	} {
		body := ObjectBody{Shapes: []props.Shape{box}, Scale: props.Vec{1, 1, 1}, Rotation: props.Quat{0, 0, 0, 1}, Frames: []*props.Frame{c.frame}}
		d, tri, ok := body.Ray([3]float64{0.2, 5, -0.05}, [3]float64{0, -1, 0}, 10, Mover)
		if !ok {
			t.Fatalf("%s: the ray down missed the box", c.name)
		}
		if got := 5 - d; math.Abs(got-c.want) > 1e-5 {
			t.Errorf("%s: met at height %.5f, want %.5f", c.name, got, c.want)
		}
		if n := TriangleNormal(tri, [3]float64{0, -1, 0}); math.Abs(n[0]-c.normal[0])+math.Abs(n[1]-c.normal[1])+math.Abs(n[2]-c.normal[2]) > 1e-4 {
			t.Errorf("%s: face normal %v, want %v", c.name, n, c.normal)
		}
	}
}

// Catches: the ground probe meeting a mesh face from behind. The client's probe passes the back of a mesh triangle (Hanamura's
// object 0x800002C9, closed underneath: a body inside it falls through the bottom face's back to the floor, run
// 20261206-142330-bc_obj428); a shot's ray (Ray) still meets either side.
func TestAGroundRayPassesTheBackOfAMeshFace(t *testing.T) {
	t.Parallel()
	box := props.BoxMesh(props.Vec{-1, 0, -1}, props.Vec{1, 2, 1}, Shots|Mover)
	body := ObjectBody{Shapes: []props.Shape{box}, Scale: props.Vec{1, 1, 1}, Rotation: props.Quat{0, 0, 0, 1}}
	down := [3]float64{0, -1, 0}
	if _, _, ok := body.GroundRay([3]float64{0.2, 1.5, -0.05}, down, 10, Mover); ok {
		t.Error("a ground ray from inside the box met its bottom face from behind")
	}
	if d, _, ok := body.GroundRay([3]float64{0.2, 5, -0.05}, down, 10, Mover); !ok || math.Abs(d-3) > 1e-5 {
		t.Errorf("a ground ray from above met the box's top at %v (%v), want 3", d, ok)
	}
	if d, _, ok := body.Ray([3]float64{0.2, 1.5, -0.05}, down, 10, Mover); !ok || math.Abs(d-1.5) > 1e-5 {
		t.Errorf("a shot's ray from inside the box met its bottom face at %v (%v), want 1.5", d, ok)
	}
}
