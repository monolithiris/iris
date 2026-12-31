// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// An Ability's cooldown variable (#61 in every hero kit, the Ability's m_out_CooldownVar) goes to the client with the Ability
// as its writer (output slot 0) and its stored value (the charge, not the countdown) while the cooldown runs, so the delta
// leaves it out between frames. Sent as a plain value the client's variable is unbound after every
// confirmation, so the Ability's update restarts the cooldown from it in every
// predicted frame, a change the next confirmation undoes; sent with the writer and the countdown, every confirmation queued
// the Ability's event 4, a restart at the client's now (autotest rein_charge_cooldown, 5da41af2): 30 to 50 ss_rollback rows a second on k2 i<kit>s61 for the whole
// cooldown of every hero (live w131, 2026-10-30: Reinhardt's Charge i2, Baptiste i4,.;
// game/systems/ability-cooldowns.md section 6/7). A frame variable's bindings set the client's binding list (store,
// read by), and the writer hook restarts the cooldown once from the value sent.
func TestACooldownGoesWithItsAbilityAsWriter(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Charge", chargeHero, 0})
	p := s.order[0]
	s.drive(0.5, actor{p, steady(input{})})
	s.drive(0.3, actor{p, steady(input{buttons: btnShift})})
	s.drive(4, actor{p, steady(input{})})
	snap := p.bodyScript.Snapshot()
	s.drive(0.5, actor{p, steady(input{})})
	later := p.bodyScript.Snapshot()
	found := false
	for id, info := range snap.Instances {
		if info.Graph != chargeGraph {
			continue
		}
		v, ok := snap.Vars.Get(driver.VarKey{id, 61})
		if !ok {
			t.Fatalf("the charge's cooldown #61 is not sent: %+v", snap.Vars)
		}
		found = true
		if f := expr.Float(v.Value); f <= 0 {
			t.Fatalf("the cooldown is %v 4 s after the charge: want it running", v.Value)
		}
		if w, _ := later.Vars.Get(driver.VarKey{id, 61}); expr.Float(w.Value) != expr.Float(v.Value) || len(w.Bindings) != 1 {
			t.Errorf("the cooldown went from %+v to %+v in 0.5 s: want the same stored value and writer (the client counts down)", v, w)
		}
		if len(v.Bindings) != 1 {
			t.Fatalf("the cooldown carries %d bindings (%+v): want its Ability as the one writer", len(v.Bindings), v)
		}
		b := v.Bindings[0]
		st, ok := snap.States.Get(driver.StateKey{id, b.State})
		if !ok || !st.Active || st.Class != "STUStatescriptStateAbility" || b.Slot != 0 {
			t.Errorf("the writer %+v is %+v (%v): want the active Ability, output slot 0", b, st, ok)
		}
	}
	if !found {
		t.Fatalf("no instance of graph %#x", chargeGraph)
	}
}
