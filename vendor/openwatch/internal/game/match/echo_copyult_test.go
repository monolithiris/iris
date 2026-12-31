// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches (live 2026-11-21 round 18b, Adaptability never met): Echo's copy spends its copied ultimate, its 0x1544 n59 sends her
// 0x11B4 with GetEntityHero(owner()) of the copy, and her 0x19EB n120 adds it to #29050, whose count of 2 unique heroes (n118)
// meets the criterion 0x7156 (n114). The copy answered asset 0 for its hero (a held entity of no player), so every copy added the
// same none and two different copied ultimates counted once. The copy answers the hero it is a copy of.
func TestEchosCopiedUltimateTellsHerTheCopiedHero(t *testing.T) {
	t.Parallel()
	reaper := heroNamed(t, "Reaper")
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroNamed(t, "Echo"), 0}, sceneHero{"Bravo", reaper, 1})
	s.acked = map[*Player]int{}
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	idle := func(seconds float64) { s.drive(seconds, actor{a, steady(input{})}, actor{e, steady(input{})}) }
	idle(0.2)
	for i := 0; i < 120 && a.driven() == nil; i++ {
		in := input{}
		if i == 0 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
	}
	if a.driven() == nil {
		t.Fatal("Echo never drove a copy")
	}
	// the copy's 0x1544 n11 holds the ability stack #33 for its first second (n12, priority 20): a press inside it is under
	idle(1.5)
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	idle(0.2)
	s.drive(0.016, actor{a, steady(input{buttons: btnUltimate})}, actor{e, steady(input{})})
	idle(3.5) // Death Blossom runs its 3 s and the charge drops to 0
	var copied expr.Array
	for _, inst := range a.bodyScript.Comp.Instances() {
		if inst.Graph != nil && inst.Graph.Index == 0x19EB {
			for _, v := range inst.Vars() {
				if v.ID == 29050 {
					copied, _ = v.Base().(expr.Array)
				}
			}
		}
	}
	for _, h := range copied {
		if asset, ok := h.(expr.Asset); ok && asset.GUID == reaper {
			return
		}
	}
	t.Fatalf("Echo's 0x19EB #29050 after a copied Death Blossom holds %v; want Reaper %016X", copied, reaper)
}
