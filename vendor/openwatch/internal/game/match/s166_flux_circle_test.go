// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
)

// Catches: Sigma's Gravitic Flux radius circle lagging behind his aim (s166, user live 7cc6ed57: "flux radius circle is laggy").
// The Flux's aim 0x1E41 n170 (STUStatescriptStateFindGround, s7) is a placement aim: the client's begin binds the point m_out_validatedPos
// (#432 VisualPos, where the cosmetic n174 draws the circle), the validity m_out_foundValidPos (#983) and the speed m_out_posChangeSpeed (#1002)
// to its own copy, whose update runs the finder every frame. The owner's frames sent #432 as a plain value, which
// cuts that link: the circle then stood at the server's point, a round trip old, stepping at frame rate.
// The owner is now sent the three outputs bound to its copy of n170, the value under them, as the other clients are (s96).
func TestS166SigmasFluxAimGoesBoundToTheOwnersCopy(t *testing.T) {
	t.Parallel()
	const (
		flux     = 0x1E41
		aimState = 7
	)
	sigma := heroGUID(t, testDeps(t), "Sigma")
	s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 0})) },
		sceneHero{"Alpha", sigma, 0})
	a := s.order[0]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	look := input{pitch: 2500}
	s.drive(0.3, actor{a, steady(look)})
	s.drive(0.05, actor{a, steady(input{buttons: btnUltimate, held: true, pitch: 2500})})
	s.drive(1.2, actor{a, steady(look)})
	snap := a.bodyScript.Snapshot()
	found := false
	for id, info := range snap.Instances {
		if info.Graph != flux {
			continue
		}
		st, ok := snap.States.Get(driver.StateKey{id, aimState})
		if !ok || !st.Active {
			t.Fatalf("the Flux aim n170 (s%d) is not on 1.2 s after the press: %+v %v", aimState, st, ok)
		}
		found = true
		for varID, slot := range map[int]int{432: 0, 983: 1, 1002: 2} {
			v, ok := snap.Vars.Get(driver.VarKey{id, varID})
			if !ok {
				t.Errorf("#%d is not in the owner's frame", varID)
				continue
			}
			bound := false
			for _, b := range v.Bindings {
				bound = bound || (b.Instance == id && b.State == aimState && b.Slot == slot)
			}
			if !bound {
				t.Errorf("the owner got #%d = %v with bindings %+v, want it bound to its copy of n170 (s%d slot %d)", varID, v.Value, v.Bindings, aimState, slot)
			}
		}
	}
	if !found {
		t.Fatalf("no instance of graph %#x in the owner's frame", flux)
	}
}
