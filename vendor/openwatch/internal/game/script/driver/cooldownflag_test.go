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

// A running cooldown goes with the binding to its Ability marked dynamic. The
// client's resolver then sets the variable's flag 0x2 and its readers take the Ability's output again
// every frame; with the flag clear the resolved copy (+0x60) was taken once and kept, and the HUD's cooldown stayed at its
// full length until the end (cd3, DLL cvr lines: the client's own link +0x29 = 1, +0x2A = 0; ours cleared it and the
// variable's flags went 0x992 -> 0x980, Helix and Rocket Punch on the Practice Range, 2026-10-31). Soldier: 76, Doomfist,
// Winston: every active Ability with a cooldown variable.
func TestARunningCooldownGoesWithADynamicBindingToItsAbility(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	for _, hero := range []uint64{guidname.HeroSoldier76, guidname.HeroDoomfist, guidname.HeroWinston} {
		b := f.body(t, hero, entityID, start)
		position, view := [3]float64{0, 0, 0}, driver.View{}
		b.Run(driver.Command{Frame: start + 1, View: &view, Position: &position, Collision: openCollision{}})
		type cooled struct {
			inst  *runtime.Instance
			state *runtime.State
			id    int
		}
		var started []cooled
		for _, inst := range b.Comp.Instances() {
			for _, state := range inst.States() {
				if state.Node.Class != "STUStatescriptStateAbility" || !state.Active {
					continue
				}
				target, ok := expr.Lvalue(state.Node.Field("m_out_CooldownVar"))
				if !ok || target.Scope != expr.InstanceScope {
					continue
				}
				inst.Write(target, true, 6.0)
				started = append(started, cooled{inst, state, target.ID})
			}
		}
		if len(started) == 0 {
			t.Fatalf("hero %#x: no active Ability with a cooldown variable", hero)
		}
		b.Run(driver.Command{Frame: start + 2, View: &view, Position: &position, Collision: openCollision{}})
		snap := b.Snapshot()
		for _, c := range started {
			v, ok := snap.Vars.Get(driver.VarKey{c.inst.ID, c.id})
			found := false
			for _, binding := range v.Bindings {
				if binding.Instance == c.inst.ID && binding.State == c.state.Index {
					found = true
					if !binding.Dynamic || binding.Framed {
						t.Errorf("hero %#x graph %#x #%d: binding %+v, want flag A set and the bit after it clear", hero,
							c.inst.Graph.Index, c.id, binding)
					}
				}
			}
			if !ok || !found {
				t.Errorf("hero %#x graph %#x #%d is sent as %+v (%v): want the binding to its Ability", hero, c.inst.Graph.Index, c.id, v, ok)
			}
		}
	}
}
