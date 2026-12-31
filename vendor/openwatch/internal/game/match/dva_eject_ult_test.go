// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// 0x276 n47 can send 0x592 to start Self-Destruct while the depleted mech still has control.
func TestDVasSelfDestructDuringMechBreakdown(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		share float64
		ticks int
		want  bool
	}{
		{"early", 1, 1, true},
		{"late", 1, 56, true},
		{"partial charge", 0.6, 25, false},
		{"after ejection", 1, 70, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, a, foe, _ := dvaMechAt(t, tc.share)
			mech := a.driven().pet
			if !s.a.m.combat.Kill(a, foe) {
				t.Fatal("the lethal hit did not land")
			}
			for range tc.ticks {
				s.drive(0.016, actor{a, steady(input{})})
			}
			if health := s.a.m.combat.Vitals(mech.ID); health == nil || !health.NoHealthLeft() {
				t.Fatal("the mech still has health")
			}
			if controlled := a.driving == mech; controlled != (tc.ticks < 60) {
				t.Fatalf("the mech is controlled at tick %d: %v", tc.ticks, controlled)
			}
			pressUlt(s, a)
			var fuse, ejectWait bool
			for _, inst := range mech.Script().Comp.Instances() {
				switch inst.Graph.Index {
				case 0xB2F:
					fuse = inst.State(6).Active // n16
				case 0x276:
					ejectWait = inst.State(9).Active // n15
				}
			}
			if fuse != tc.want {
				t.Fatalf("Self-Destruct fuse active = %t after ult at tick %d with %.0f%% charge, want %t (owner dead %t)", fuse, tc.ticks, 100*tc.share, tc.want, mech.Script().Comp.OwnerDead)
			}
			if tc.want {
				if a.driving != nil || ejectWait || ultCharge(mech.Script()) != 0 {
					t.Fatalf("the pilot still drives the mech = %t, natural eject wait = %t, mech charge = %.1f", a.driving != nil, ejectWait, ultCharge(mech.Script()))
				}
				s.drive(4, actor{a, steady(input{})})
				if charge, cost := steeredCharge(t, a); cost <= 0 || charge < cost || !mech.Gone() {
					t.Errorf("after the fuse, Call Mech is at %.1f of %.1f and the wreck is gone = %t", charge, cost, mech.Gone())
				}
			}
		})
	}
}

func TestDVasCallMechWaitsForTheEjectLock(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		ticks    int
		buffered bool
	}{
		{"before buffer", 30, false},
		{"inside buffer", 56, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, a, foe, _ := dvaMechAt(t, 1)
			idle := actor{a, steady(input{})}
			if !s.a.m.combat.Kill(a, foe) {
				t.Fatal("the lethal hit did not land")
			}
			for i := 0; i < 80 && a.driving != nil; i++ {
				s.drive(0.016, idle)
			}
			if a.driving != nil {
				t.Fatal("the natural eject did not return the pilot's controls")
			}
			if _, err := s.a.m.FillUltimate(a, 1); err != nil {
				t.Fatal(err)
			}
			var locked, casting func() bool
			for _, inst := range a.bodyScript.Comp.Instances() {
				if inst.Graph.Index == 0x26A {
					locked = func() bool { return inst.State(64).Active } // n125
					casting = func() bool { return inst.State(6).Active } // n12
					break
				}
			}
			if locked == nil || !locked() {
				t.Fatal("the pilot has no Call Mech lock after ejection")
			}
			for range tc.ticks {
				s.drive(0.016, idle)
			}
			if !locked() {
				t.Fatal("the Call Mech lock ended before the press")
			}
			s.drive(0.016, actor{a, steady(input{buttons: btnUltimate})})
			cast := false
			for range 40 {
				if casting() {
					if locked() {
						t.Fatal("Call Mech started during the ejection lock")
					}
					cast = true
				}
				s.drive(0.016, idle)
			}
			if locked() || cast != tc.buffered {
				t.Fatalf("after the lock, cast = %t, lock = %t, want cast = %t", cast, locked(), tc.buffered)
			}
		})
	}
}
