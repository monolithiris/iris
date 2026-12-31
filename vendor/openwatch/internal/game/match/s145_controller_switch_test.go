// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// s145 (live 20261108-live_7cc6ed57): D.Va's pilot weapon 0x2B8 n70 (state 29, STUConfigVarGetEntityController(GetOwner)) and her mech's
// 0x276 n728 (state 65, !STUConfigVarGetEntityController(GetOwner) && !#842) are BooleanSwitches on the controller of their own entity. A polled
// switch whose natives are not trusted is kept from the client (sendsState), so the client, which runs them on, saw them off
// in every snapshot: 9 + 4 real rollbacks (2B8 i8n66=1/0, 276 i3n110=1/0). The client's controller evaluator (
// ) reads the asked entity's own component 43, and her body and her mech are entities her client holds
// (runtime.heldNatives, driver.BodyWorld.OwnerHolds), so such a switch is sent while the server holds it on. While she rides,
// 0x276 n11 (state 8) on the mech and 0x26A n36 (state 2) on the pilot are switches of that kind.
// Catches: STUConfigVarGetEntityController about an entity the owner's client holds counting as untrusted.
func TestS145DVaControllerSwitchesAreSentWhileOn(t *testing.T) {
	t.Parallel()
	s, _ := deployRun(t, "D.Va", 0, false, false, 0.2)
	p := s.order[0]
	if mv, _ := p.steered(); mv == p.mover {
		t.Fatal("D.Va's controls never reached the mech")
	}
	drive := ackedDrive(s, p)
	drive(0.1, nil)
	_, mech := p.steered()
	want := map[[2]int]bool{{0x0276, 8}: false, {0x026A, 2}: false}
	for _, script := range []*driver.BodyScript{mech, p.Script()} {
		snap := script.Snapshot()
		for _, in := range script.Comp.Instances() {
			for _, st := range in.States() {
				if !st.Active || !st.Networked() || !st.Natives[expr.ControllerClass+runtime.HeldSuffix] || st.Node.Class != "STUStatescriptStateBooleanSwitch" {
					continue
				}
				trusted := true
				for native := range st.Natives {
					trusted = trusted && driver.TrustedNative(native)
				}
				if !trusted {
					continue
				}
				if _, ok := want[[2]int{in.Graph.Index, st.Index}]; ok {
					want[[2]int{in.Graph.Index, st.Index}] = true
				}
				if info, ok := snap.States.Get(driver.StateKey{in.ID, st.Index}); !ok || !info.Active {
					t.Errorf("0x%X state %d (natives %v) is on on the server but not sent", in.Graph.Index, st.Index, st.Natives)
				}
			}
		}
	}
	for k, seen := range want {
		if !seen {
			t.Errorf("0x%X state %d was not on as a held controller switch", k[0], k[1])
		}
	}
}

// Tracer's Recall switch 0x1A n11 (state 8, !#62e && STUConfigVarGetEntityCombinedMaxHealth of her body > 0) was kept from her client: the maximum
// health was no trusted native, so the client never ran it and never began the keeper (state 4) at the rewind's end, one
// rollback per Recall (live probe 2026-11-13). Her client holds her body and answers its maximum health as the server
// does (runtime.heldNatives).
// Catches: STUConfigVarGetEntityCombinedMaxHealth about the body counting as untrusted.
func TestTracerRecallSwitchIsSentWhileOn(t *testing.T) {
	t.Parallel()
	s, _ := deployRun(t, "Tracer", 0, false, false, 0.2)
	script := s.order[0].Script()
	snap := script.Snapshot()
	for _, in := range script.Comp.Instances() {
		if in.Graph.Index != 0x1A {
			continue
		}
		for _, st := range in.States() {
			if st.Index != 8 {
				continue
			}
			if !st.Active || !st.Natives["STUConfigVarGetEntityCombinedMaxHealth"+runtime.HeldSuffix] {
				t.Fatalf("state 8 active %v natives %v: want on, asking the body's maximum health", st.Active, st.Natives)
			}
			if info, ok := snap.States.Get(driver.StateKey{in.ID, st.Index}); !ok || !info.Active {
				t.Fatalf("state 8 (natives %v) is on on the server but not sent", st.Natives)
			}
			return
		}
	}
	t.Fatal("Tracer has no 0x1A state 8")
}
