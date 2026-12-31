// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
)

const (
	btnSecondary        = 0x02
	scopeHero    uint64 = guidname.HeroWidowmaker // the rifle's scope, graph 0x1B
	chargeScope  uint64 = guidname.HeroAna        // the rifle's scope charge, graph 0xB94
)

// The scope (graph 0x1B n35 begins n199) pushes an entry on the entity variable 23184 whose value reads the variable itself
// (#23184 + 0.65): the weapons' slowdown, which the mover reads as the speed scale 1 + (-max(#23184, #23186)) = 0.35. The
// frame carries the variable with the value under the entry (none here) and the entry's binding, not the effective 0.65: the
// client builds the entry on what it receives and added it twice (1.3:
// speed scale 0, the client frozen while the server moved, MEASURED in the 2026-10-13 05:53 session). After
// commit a5644179.
func TestTheScopeSendsItsSlowdownWithTheValueUnderTheEntry(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Scope", scopeHero, 0})
	w := s.order[0]
	s.drive(0.5, actor{w, steady(input{})})
	s.drive(1.0, actor{w, steady(input{buttons: btnSecondary, held: true})})
	snap := w.bodyScript.Snapshot()
	v, ok := snap.Vars.Get(driver.VarKey{0, 23184})
	if !ok || len(v.Bindings) == 0 {
		t.Fatalf("the scoped variable 23184 is not sent with its entry: %+v (%v)", v, ok)
	}
	if v.Value != nil {
		t.Errorf("the variable carries %v: want the value under the entry (none), the client adds the entry's 0.65 itself", v.Value)
	}
	if got := w.mover.SpeedScale(); got < 0.34 || got > 0.36 {
		t.Errorf("the server's speed scale is %v, want 0.35", got)
	}
}

// A variable a chase moves goes to the client with the chase state as its writer: the rifle's scope charge (graph 0xB94,
// variable 169, chased to 1 in a quarter second while the secondary button is held) is what the scoped states' switch reads.
// Sent as a plain value it was two frames old when a frame landed and the client's switch turned over two frames after the
// server's (MEASURED in the 2026-10-13 16:49 session, 0.11 m per scope). After commit da827f0e.
func TestAChasedVariableGoesWithItsChaseAsWriter(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Charge", chargeScope, 0})
	p := s.order[0]
	s.drive(0.5, actor{p, steady(input{})})
	s.drive(0.1, actor{p, steady(input{buttons: btnSecondary, held: true})})
	snap := p.bodyScript.Snapshot()
	found := false
	for id, info := range snap.Instances {
		if info.Graph != 0xB94 {
			continue
		}
		v, ok := snap.Vars.Get(driver.VarKey{id, 169})
		if !ok {
			continue
		}
		found = true
		if len(v.Bindings) != 1 {
			t.Fatalf("the scope charge carries %d bindings (%+v): want its chase as the one writer", len(v.Bindings), v)
		}
		b := v.Bindings[0]
		st, ok := snap.States.Get(driver.StateKey{id, b.State})
		if !ok || !st.Active || st.Class != "STUStatescriptStateChaseVar" {
			t.Errorf("the writer %+v is %+v (%v): want an active chase", b, st, ok)
		}
	}
	if !found {
		t.Fatalf("no instance of graph 0xB94 carries variable 169: %+v", snap.Vars)
	}
}
