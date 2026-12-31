// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// varAnyScope is a variable's value in the instance (by id) or, when it has none there, the body's entity scope.
func varAnyScope(p *Player, instance, id int) expr.Value {
	if inst := p.bodyScript.Comp.Instance(instance); inst != nil {
		if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
			return v.Value()
		}
	}
	if v := p.bodyScript.Comp.EntityVar(id, false); v != nil {
		return v.Value()
	}
	return nil
}

// Catches: Doomfist's Rocket Punch view lock (0xD06 n81, s45, STUStatescriptStateLimitAim) leaving #2013 unbound in his frames. The client's
// begin links the variable m_out_BaseYawInDegreesWS (config +0x118) to the lock at output slot 0 (: r8d 0,
// flag A 1, the second bit 0) and its output is (+0x204 + +0x1EC) * 57.29578, the yaw its payload holds in degrees
// , so his client held #2013 bound (b1) while the server's frame had it unbound
// (p110_latency, the 16:17 session: the first chunk after the release of 5 of 6 flights). Its end bakes the output, the
// lock's yaw in degrees, into the base: after the punch the client held
// #2013 -90.0 unbound against the server's none (run 20261103-182105-p110_pingrb3, frame 3748).
func TestDoomfistsPunchViewLockBindsItsVariable(t *testing.T) {
	t.Parallel()
	const graph, lock, locked = 0xD06, 45, 2013
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Doomfist", heroNamed(t, "Doomfist"), 0})
	p := s.order[0]
	const facingWest = -16384 // s16 units: -90 degrees, the live run's facing (#501 -90)
	s.drive(0.5, actor{p, steady(input{held: true, yaw: facingWest})})
	punch := -1
	for id, info := range p.bodyScript.Snapshot().Instances {
		if info.Graph == graph {
			punch = id
		}
	}
	if punch < 0 {
		t.Fatalf("no instance of graph %#x", graph)
	}
	seen, ended := 0, false
	var facing, yaw float64 // #501 (the lock's m_baseYawInDegrees, degrees) and the lock's output from it
	for step := 0; step < 120; step++ {
		in := input{held: true, yaw: facingWest}
		if step < 40 {
			in.buttons = btnSecondary
		}
		s.drive(0.016, actor{p, steady(in)})
		snap := p.bodyScript.Snapshot()
		st, ok := snap.States.Get(driver.StateKey{punch, lock})
		if !ok || !st.Active {
			if seen > 0 && !ended {
				ended = true
				v, ok := snap.Vars.Get(driver.VarKey{0, locked})
				if f, isFloat := v.Value.(float64); !ok || !isFloat || f != yaw || len(v.Bindings) != 0 {
					t.Fatalf("step %d: #%d is %+v (%v) after the view lock ended: want the lock's yaw %v (#501 %v) baked, unbound", step, locked, v, ok, yaw, facing)
				}
			}
			continue
		}
		seen++
		facing = expr.Float(varAnyScope(p, punch, 501))
		yaw = expr.F32(expr.F32(facing*float64(float32(0.017453292))) * float64(float32(57.29578)))
		v, ok := snap.Vars.Get(driver.VarKey{0, locked})
		if !ok || len(v.Bindings) != 1 || v.Bindings[0].Instance != punch || v.Bindings[0].State != lock || v.Bindings[0].Slot != 0 {
			t.Fatalf("step %d: #%d is %+v (%v) while the view lock s%d is on: want it bound to the lock, slot 0", step, locked, v, ok, lock)
		}
	}
	if facing == 0 {
		t.Fatalf("#501 (the lock's yaw) is 0 facing west: want the facing in degrees")
	}
	if seen == 0 || !ended {
		t.Fatalf("the view lock was on in %d samples and ended %v in a Rocket Punch", seen, ended)
	}
}
