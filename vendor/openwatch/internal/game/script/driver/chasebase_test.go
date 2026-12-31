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

// A chased variable goes with the value under the chase (the start its begin wrote) and the binding to the chase, not the
// chase's output at the frame's end: the client's own chase writes over the base, so a progressed base undid the frame
// (Reinhardt's swing countdown #215 of graph 0x48 n56: 0.649 sent, 0.65 predicted; dt1 runs 2026-10-31 02:38).
func TestAChasedVariableGoesWithTheChasesStart(t *testing.T) {
	t.Parallel()
	const hammerGraph, countdown = 0x48, 215
	b := loadFixture(t).body(t, guidname.HeroSoldier76, entityID, start, func(c *driver.Config) { c.Initial = []int{hammerGraph} })
	var inst *runtime.Instance
	for _, in := range b.Comp.Instances() {
		if in.Graph.Index == hammerGraph {
			inst = in
		}
	}
	if inst == nil {
		t.Fatalf("no instance of graph %#x", hammerGraph)
	}
	var chase *runtime.State
	for _, node := range inst.Graph.Nodes {
		if node.Class == "STUStatescriptStateChaseVar" && chase == nil {
			chase = inst.NodeState(node) // n56, the first of the three chases of #215
		}
	}
	if chase == nil {
		t.Fatal("graph 0x48 has no chase")
	}
	position, view := [3]float64{0, 0, 0}, driver.View{}
	b.Run(driver.Command{Frame: start + 1, View: &view, Position: &position, Collision: openCollision{}})
	// begun at the next frame's first ms, where the graph's n58 (a chase of #215 from its value) begins too: begun at this
	// frame's last ms, n58 reads n56's point 1 ms on (0.649), as the client's getter would
	b.Comp.Now++
	chase.Begin(0)
	for f := start + 2; f <= start+4; f++ {
		b.Run(driver.Command{Frame: f, View: &view, Position: &position, Collision: openCollision{}})
	}
	if !chase.Active {
		t.Fatal("the chase is over")
	}
	if now := expr.Float(inst.FindVar(expr.InstanceScope, countdown, false).Value()); now >= 0.65 {
		t.Fatalf("the countdown reads %v: want it under 0.65 (the chase runs)", now)
	}
	v, ok := b.Snapshot().Vars.Get(driver.VarKey{inst.ID, countdown})
	bound := false
	for _, binding := range v.Bindings {
		bound = bound || (binding.Instance == inst.ID && binding.State == chase.Index)
	}
	if !ok || !bound || v.Value == nil || expr.F32(expr.Float(v.Value)) != expr.F32(0.65) {
		t.Errorf("#%d is sent as %+v (%v): want 0.65 (the chase's start) and the binding to the chase", countdown, v, ok)
	}
}
