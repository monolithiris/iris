// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: a scored event's charge (chargeUltimate) sent to the body Echo left parked while she drives her Duplicate copy. The
// copy is what her controls act on and what her meter shows (FillUltimate, combat's steeredScript for damage dealt), and the
// parked body's 0x0B8B drops charge while her ultimate runs (#842e), so the points went nowhere.
func TestScoredChargeGoesToTheDuplicateCopyEchoDrives(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroNamed(t, "Echo"), 0}, sceneHero{"Bravo", heroNamed(t, "Ashe"), 1})
	s.acked = map[*Player]int{}
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{e, steady(input{})})
	for i := 0; i < 120 && a.driven() == nil; i++ {
		in := input{}
		if i == 0 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
	}
	d := a.driven()
	if d == nil || d.script == nil {
		t.Fatal("Echo never drove the copy")
	}
	copyBefore, bodyBefore := ultCharge(d.script), ultCharge(a.bodyScript)
	s.a.m.chargeUltimate(a, 100)
	s.drive(0.05, actor{a, steady(input{})}, actor{e, steady(input{})})
	copyAfter, bodyAfter := ultCharge(d.script), ultCharge(a.bodyScript)
	if copyAfter-copyBefore < 100 {
		t.Errorf("the copy Echo drives took %.0f of a scored event's 100 points (her parked body %.0f -> %.0f)", copyAfter-copyBefore, bodyBefore, bodyAfter)
	}
}
