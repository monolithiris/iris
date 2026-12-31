// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Every binding goes with flag A (+0x29) and the bit after it (+0x2A) as the client's own link of that state class sets them
// : a StateStack's flag A is whether its m_value read a
// variable with a dynamic binding,
// its bit m_subCommandFrameAccuracy == 0; every other class's link has 1 and 0 (the Ability's push, the chase at
// , the volley, the grapple). Before cd4 the Ability's stack push and the grapple's outputs
// went with flag A clear, so the client took their value once and kept it.
func TestEveryBindingGoesWithTheClientsFlagsOfItsStateClass(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	counts := map[string]int{}
	// Soldier: 76, Doomfist, Winston, Tracer, Genji, Reinhardt, D.Va
	for _, hero := range []uint64{guidname.HeroSoldier76, guidname.HeroDoomfist, guidname.HeroWinston, guidname.HeroTracer,
		guidname.HeroGenji, guidname.HeroReinhardt, guidname.HeroDVa} {
		b := f.body(t, hero, entityID, start)
		position, view := [3]float64{0, 0, 0}, driver.View{}
		// each button held for 4 frames then let go for 4, the snapshot checked at every frame: the presses push Abilities
		frame := start
		for bit := 0; bit < 16; bit++ {
			for step := 0; step < 8; step++ {
				frame++
				buttons := 0
				if step < 4 {
					buttons = 1 << bit
				}
				b.Run(driver.Command{Frame: frame, Buttons: buttons, View: &view, Position: &position, Collision: openCollision{}})
				check(t, hero, b, counts)
			}
		}
	}
	t.Logf("bindings by class: %v", counts)
	if counts["STUStatescriptStateAbility"] == 0 {
		t.Errorf("no Ability binding seen: %v", counts)
	}
}

func check(t *testing.T, hero uint64, b *driver.BodyScript, counts map[string]int) {
	t.Helper()
	states := map[[2]int]*runtime.State{}
	for _, inst := range b.Comp.Instances() {
		for _, state := range inst.States() {
			states[[2]int{inst.ID, state.Index}] = state
		}
	}
	for _, entry := range b.Snapshot().Vars.Flat() {
		key, v := entry.Key, entry.Value
		for _, binding := range v.Bindings {
			state := states[[2]int{binding.Instance, binding.State}]
			if state == nil {
				t.Fatalf("hero %#x var %v: binding to a state the body does not have: %+v", hero, key, binding)
			}
			class := state.Node.Class
			counts[class]++
			if binding.Dynamic {
				counts["dynamic "+class]++
			}
			if class != "STUStatescriptStateStack" && class != stuname.STUStatescriptStateStackAnimParam {
				if !binding.Dynamic || binding.Framed {
					t.Errorf("hero %#x var %v: %s binding %+v, want flag A set and the bit after it clear", hero, key, class, binding)
				}
				continue
			}
			want := false
			for _, read := range state.Watched() {
				for _, link := range read.Links {
					other := link.State.Node.Class
					if link.State != state && link.State.Active && other != "STUStatescriptStateStack" && other != stuname.STUStatescriptStateStackAnimParam {
						want = true
					}
				}
			}
			if binding.Dynamic != want && want {
				t.Errorf("hero %#x var %v: stack binding %+v, its m_value reads a dynamically bound variable", hero, key, binding)
			}
			if binding.Dynamic && binding.Framed == data.Truthy(state.Node.Fields[stuname.M_subCommandFrameAccuracy]) {
				t.Errorf("hero %#x var %v: stack binding %+v, want the bit after flag A = ("+stuname.M_subCommandFrameAccuracy+" == 0)", hero, key, binding)
			}
		}
	}
}
