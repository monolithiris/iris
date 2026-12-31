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

// Tracer's Pulse Pistols (graph 0x16 n12, a WeaponVolley): the client's volley binds its outputs at its begin and writes them
// through the binding (: m_out_Ammo +0x1E8 by, m_out_FireRate +0x1F0 and m_out_SpreadProgress +0x1F8 by, the
// progress at +0x28C held to [0, 1]), so a frame carries its ammunition #53 (AmmoInClip) and spread progress #231
// (SpreadProgress) with the binding to the volley and the value under it (dt3 rows: client b1, server unbound / absent).
func TestAVolleysOutputsGoWithTheBindingToTheVolley(t *testing.T) {
	t.Parallel()
	const pistols, ammo, progress = 0x16, 53, 231
	const tracerHero = guidname.HeroTracer
	b := loadFixture(t).body(t, tracerHero, entityID, start, func(c *driver.Config) { c.Initial = []int{pistols} })
	var inst *runtime.Instance
	for _, in := range b.Comp.Instances() {
		if in.Graph.Index == pistols {
			inst = in
		}
	}
	if inst == nil {
		t.Fatalf("no instance of graph %#x", pistols)
	}
	var volley *runtime.State
	for _, node := range inst.Graph.Nodes {
		if node.Class == "STUStatescriptStateWeaponVolley" && volley == nil {
			volley = inst.NodeState(node)
		}
	}
	if volley == nil {
		t.Fatal("graph 0x16 has no volley")
	}
	position, view := [3]float64{0, 0, 0}, driver.View{}
	b.Run(driver.Command{Frame: start + 1, View: &view, Position: &position, Collision: openCollision{}})
	inst.FindVar(expr.InstanceScope, ammo, true).SetBase(40)
	volley.Begin(0)
	b.Run(driver.Command{Frame: start + 2, View: &view, Position: &position, Collision: openCollision{}})
	if !volley.Active {
		t.Fatal("the volley is over")
	}
	snap := b.Snapshot()
	for _, id := range []int{ammo, progress} {
		v, ok := snap.Vars.Get(driver.VarKey{inst.ID, id})
		bound := false
		for _, binding := range v.Bindings {
			bound = bound || (binding.Instance == inst.ID && binding.State == volley.Index)
		}
		if !ok || !bound || v.Value == nil {
			t.Errorf("#%d is sent as %+v (%v): want a value and the binding to the volley", id, v, ok)
		}
	}
}

// The owner delta of the frame a volley begins in carries its ammunition #53 with the binding to the volley, as every later frame
// does: the client's prediction of that frame ran the volley's deferred StartFiring outside a packet (inst+0x318 bit 10
// clear), which links slot 0 through, so its variable holds one binding (+0x48 = 1) at the frame's end;
// the confirmed frame is the packet applied, and the StartFiring a packet's begin
// runs skips the links (bit 10 set). Sent as a plain value (the old volleyStart override), the confirmed #53 had no binding
// at every burst's begin: live p110_bapshake run 2026-11-03 10:16 (Baptiste 0x1932, client b1, confirmed unbound).
func TestTheBeginFramesDeltaBindsTheVolleysAmmunition(t *testing.T) {
	t.Parallel()
	const pistols, ammo = 0x16, 53
	const tracerHero = guidname.HeroTracer
	b := loadFixture(t).body(t, tracerHero, entityID, start, func(c *driver.Config) { c.Initial = []int{pistols} })
	var inst *runtime.Instance
	for _, in := range b.Comp.Instances() {
		if in.Graph.Index == pistols {
			inst = in
		}
	}
	if inst == nil {
		t.Fatalf("no instance of graph %#x", pistols)
	}
	var volley *runtime.State
	for _, node := range inst.Graph.Nodes {
		if node.Class == "STUStatescriptStateWeaponVolley" && volley == nil {
			volley = inst.NodeState(node)
		}
	}
	if volley == nil {
		t.Fatal("graph 0x16 has no volley")
	}
	position, view := [3]float64{0, 0, 0}, driver.View{}
	inst.FindVar(expr.InstanceScope, ammo, true).SetBase(40)
	b.Run(driver.Command{Frame: start + 1, View: &view, Position: &position, Collision: openCollision{}})
	base := b.Snapshot()
	if st, _ := base.States.Get(driver.StateKey{inst.ID, volley.Index}); st.Active {
		t.Fatal("the volley is on before its begin")
	}
	volley.Begin(0)
	b.Run(driver.Command{Frame: start + 2, View: &view, Position: &position, Collision: openCollision{}})
	if !volley.Active {
		t.Fatal("the volley is over")
	}
	_, _, left, err := b.Delta(base, driver.Carried{}, start+2, false)
	if err != nil {
		t.Fatal(err)
	}
	v, ok := left.Vars.Get(driver.VarKey{inst.ID, ammo})
	bound := false
	for _, binding := range v.Bindings {
		bound = bound || (binding.Instance == inst.ID && binding.State == volley.Index && binding.Slot == 0)
	}
	if !ok || !bound || expr.Int(v.Value) != 40 {
		t.Errorf("the begin frame leaves #%d as %+v (%v): want 40 bound to the volley's slot 0", ammo, v, ok)
	}
}

// A correction carries a volley's ammunition #53 and spread progress #231 unchanged, before the server has run any shot: the
// client's first predicted write of them undoes to no value on whichever correction arrives after it, and one sent before the
// server saw the shot has no write to carry them for. A frame that is no correction undoes nothing and leaves them out.
func TestACorrectionCarriesTheVolleysOutputsUnchanged(t *testing.T) {
	t.Parallel()
	const pistols, ammo, progress = 0x16, 53, 231
	const tracerHero = guidname.HeroTracer
	b := loadFixture(t).body(t, tracerHero, entityID, start, func(c *driver.Config) { c.Initial = []int{pistols} })
	var inst *runtime.Instance
	for _, in := range b.Comp.Instances() {
		if in.Graph.Index == pistols {
			inst = in
		}
	}
	if inst == nil {
		t.Fatalf("no instance of graph %#x", pistols)
	}
	position, view := [3]float64{0, 0, 0}, driver.View{}
	inst.FindVar(expr.InstanceScope, ammo, true).SetBase(40)
	inst.FindVar(expr.InstanceScope, progress, true).SetBase(0.0)
	b.Run(driver.Command{Frame: start + 1, View: &view, Position: &position, Collision: openCollision{}})
	base := b.Snapshot()
	b.Run(driver.Command{Frame: start + 2, View: &view, Position: &position, Collision: openCollision{}})
	for _, correction := range []bool{true, false} {
		_, keys, _, err := b.Delta(base, driver.Carried{}, start+2, correction)
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range []int{ammo, progress} {
			if got := keys[driver.Key{Kind: driver.KindVar, A: inst.ID, B: id}]; got != correction {
				t.Errorf("correction %v: #%d carried %v", correction, id, got)
			}
		}
	}
}
