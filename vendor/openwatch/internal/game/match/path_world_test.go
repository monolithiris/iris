// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/collision"
	"openwatch/internal/game/mapobjs"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

func TestANavigationSnapshotKeepsTheDoorPoseItWasGiven(t *testing.T) {
	component := runtime.NewComponent(runtime.Config{Entity: 1, Names: scripttest.Names(), World: &runtime.BaseWorld{}})
	shape := props.Shape{Kind: props.Sphere, Mask: collision.Mover, Radius: 1}
	s := solid{runner: &mapobjs.Runner{Comp: component},
		body: collision.ObjectBody{Shapes: []props.Shape{shape}, Translation: props.Vec{2, 1, 0}, Scale: props.Vec{1, 1, 1}, Rotation: props.Quat{0, 0, 0, 1}},
		low:  [3]float64{1, 0, -1}, high: [3]float64{3, 2, 1}, stamped: true}
	m := &Match{deps: &Deps{}}
	m.base = (&collision.Cache{}).World(nil)
	m.solids = []solid{s}
	old := m.pathWorld()
	if _, _, hit := old.RayHit([3]float64{0, 1, 0}, [3]float64{1, 0, 0}, 5, collision.Mover, nil); !hit {
		t.Fatal("the current scripted door was omitted from navigation")
	}
	m.solids[0].body.Translation = props.Vec{20, 1, 0}
	m.solids[0].low, m.solids[0].high = [3]float64{19, 0, -1}, [3]float64{21, 2, 1}
	fresh := m.pathWorld()
	if _, _, hit := fresh.RayHit([3]float64{0, 1, 0}, [3]float64{1, 0, 0}, 5, collision.Mover, nil); hit {
		t.Fatal("a new navigation request retained the old closed door")
	}
	if _, _, hit := old.RayHit([3]float64{0, 1, 0}, [3]float64{1, 0, 0}, 5, collision.Mover, nil); !hit {
		t.Fatal("the worker's frozen door changed under its search")
	}
}

func TestNavigationClearanceUsesPhysicalGroundRatherThanVoxelHeight(t *testing.T) {
	triangles := append(blockTriangles(block{-2, 2, -0.5, 0, -2, 2}), blockTriangles(block{0.5, 0.6, 0, 0.65, -1, 1})...)
	w := collision.NewWorld(triangles, nil, nil, "low railing", nil)
	f := floor{w: w, category: collision.Team0}
	a, b := [3]float32{0.125, 0.25, 0}, [3]float32{0.875, 0.25, 0}
	if f.pathGeometry()(a, b) {
		t.Fatal("a ray from the voxel's elevated floor walked through a physical railing")
	}
}

func TestNavigationClearanceKeepsTheWalkersBodyOutOfNarrowGaps(t *testing.T) {
	triangles := blockTriangles(block{-2, 2, -0.5, 0, -2, 2})
	triangles = append(triangles, blockTriangles(block{0.5, 0.6, 0, 2, -1, -0.2})...)
	triangles = append(triangles, blockTriangles(block{0.5, 0.6, 0, 2, 0.2, 1})...)
	f := floor{w: collision.NewWorld(triangles, nil, nil, "narrow gate", nil), radius: 0.3, category: collision.Team0}
	if f.pathGeometry()([3]float32{0.125, 0.25, 0}, [3]float32{0.875, 0.25, 0}) {
		t.Fatal("a centre ray sent the 0.6-metre body through a 0.4-metre gap")
	}
}

func TestAWalkingTargetAboveItsFloorUsesThatFloorWithoutMovingTheTarget(t *testing.T) {
	f := floor{w: collision.FlatWorld(0, 10), category: collision.Team0}
	airborne := [3]float64{1, 1.3, 2}
	if anchor := f.walkAnchor(airborne); anchor != ([3]float64{1, 0, 2}) {
		t.Fatalf("airborne walk anchor=%v", anchor)
	}
	if airborne != ([3]float64{1, 1.3, 2}) {
		t.Fatal("choosing a path anchor moved the target")
	}
}

func TestNavigationClearanceUsesARoundFrontInsteadOfSquareCorners(t *testing.T) {
	triangles := blockTriangles(block{-2, 2, -0.5, 0, -2, 2})
	triangles = append(triangles, blockTriangles(block{0.65, 0.7, 0, 2, -2, 2})...)
	f := floor{w: collision.NewWorld(triangles, nil, nil, "capsule beside wall", nil), radius: 0.5, category: collision.Team0}
	// Every centre remains at least 0.58 metres from the wall. Extending a
	// side ray by another radius instead tests a square's fictitious corner.
	if !f.pathGeometry()([3]float32{0, 0.25, 0}, [3]float32{0.07, 0.25, 0.12}) {
		t.Fatal("a square front corner rejected a clear circular body")
	}
}
