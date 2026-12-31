// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// A TrackRay's linked output goes with the binding to the state and the value under it, not the point at the frame's end: the
// client's begin links it, and a frame with the value alone cut that link (Chain Hook's #1B0 of graph 456, slot 5, client
// one binding and server none in every row of a game run).
func TestATrackRaysPointGoesWithItsBinding(t *testing.T) {
	t.Parallel()
	const hookGraph, point, normal = 456, 0x1B0, 0x1B2
	b := loadFixture(t).body(t, guidname.HeroSoldier76, entityID, start, func(c *driver.Config) { c.Initial = []int{hookGraph} })
	var inst *runtime.Instance
	for _, in := range b.Comp.Instances() {
		if in.Graph.Index == hookGraph {
			inst = in
		}
	}
	if inst == nil {
		t.Fatalf("no instance of graph %#x", hookGraph)
	}
	var ray *runtime.State
	for _, node := range inst.Graph.Nodes {
		if node.Class == "STUStatescriptStateTrackRay" {
			ray = inst.NodeState(node)
		}
	}
	if ray == nil {
		t.Fatal("graph 456 has no TrackRay")
	}
	position, view := [3]float64{0, 0, 0}, driver.View{}
	b.Run(driver.Command{Frame: start + 1, View: &view, Position: &position, Collision: openCollision{}})
	ray.Begin(0)
	if !ray.Active || !ray.Networked() {
		t.Fatalf("the TrackRay: on %v, networked %v", ray.Active, ray.Networked())
	}
	snap := b.Snapshot()
	for _, c := range []struct{ id, slot int }{{point, 5}, {normal, 0}} {
		v, ok := snap.Vars.Get(driver.VarKey{inst.ID, c.id})
		bound := false
		for _, binding := range v.Bindings {
			bound = bound || (binding.Instance == inst.ID && binding.State == ray.Index && binding.Slot == c.slot)
		}
		if !ok || !bound {
			t.Errorf("#%X is sent as %+v (%v): want the binding to the TrackRay at slot %d", c.id, v, ok, c.slot)
		}
	}
}

// A CosmeticEntity's handle goes with the binding to the state and as the value: the client's begin (
// ) links it and its record holds it as the base. The frame's value alone cut that link (Ana 0xBDD n11 #49, Ashe
// 0x1513/0x14FD #7506, Roadhog 0x240 #2712, Widowmaker 0x5A #93: kit sweep 2026-11-14, ss_rollback with the client bound 1 and
// the server 0, values equal); the binding alone left the server's base empty (same rows).
func TestACosmeticEntitysHandleGoesWithItsBinding(t *testing.T) {
	t.Parallel()
	const grenadeGraph, handle = 0xBDD, 49
	b := loadFixture(t).body(t, guidname.HeroSoldier76, entityID, start, func(c *driver.Config) { c.Initial = []int{grenadeGraph} })
	var inst *runtime.Instance
	for _, in := range b.Comp.Instances() {
		if in.Graph.Index == grenadeGraph {
			inst = in
		}
	}
	if inst == nil {
		t.Fatalf("no instance of graph %#x", grenadeGraph)
	}
	var cosmetic *runtime.State
	for _, node := range inst.Graph.Nodes {
		if node.Class == "STUStatescriptStateCosmeticEntity" {
			cosmetic = inst.NodeState(node)
		}
	}
	if cosmetic == nil {
		t.Fatalf("graph %#x has no CosmeticEntity", grenadeGraph)
	}
	position, view := [3]float64{0, 0, 0}, driver.View{}
	b.Run(driver.Command{Frame: start + 1, View: &view, Position: &position, Collision: openCollision{}})
	cosmetic.Begin(0)
	if !cosmetic.Active || !cosmetic.Networked() {
		t.Fatalf("the CosmeticEntity: on %v, networked %v", cosmetic.Active, cosmetic.Networked())
	}
	v, ok := b.Snapshot().Vars.Get(driver.VarKey{inst.ID, handle})
	bound := false
	for _, binding := range v.Bindings {
		bound = bound || (binding.Instance == inst.ID && binding.State == cosmetic.Index && binding.Slot == 0)
	}
	if want := cosmetic.H.Output(0); !ok || !bound || v.Value != want {
		t.Errorf("#%d is sent as %+v (%v): want the binding to the CosmeticEntity and its handle %v", handle, v, ok, want)
	}
	// after the end the client's record holds an empty handle, unbound (the same rows once the handle went with its binding)
	cosmetic.End(true)
	if v, ok := b.Snapshot().Vars.Get(driver.VarKey{inst.ID, handle}); !ok || v.Value != (expr.Handle{}) || len(v.Bindings) != 0 {
		t.Errorf("#%d after the end is sent as %+v (%v): want an empty handle, unbound", handle, v, ok)
	}
}
