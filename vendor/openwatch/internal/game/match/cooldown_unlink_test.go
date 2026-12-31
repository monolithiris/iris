// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/runtime"
)

// Catches: an Ability holding its cooldown variable linked after the cooldown reached 0. The client's update unlinks it
// then and links it
// again only when the update finds a value above 0 unlinked. So a graph's later
// write stays the base as written: Mercy's Valkyrie resets Guardian Angel's cooldown with SetVar #61 = 0 (graph 0x6E n55 -> n94
// Wait 0.05 s -> n58, an int), which the client holds as the int 0. The server kept the link and sent the Ability's output, the
// float 0.0: one real ss_same row per Valkyrie (DLL `!v003D0003=0.200000000/0.300000000`, client int vs server float, matrix
// Mercy_ultimate 2026-11-15).
func TestAnAbilityAtZeroLetsGoOfItsCooldownVariable(t *testing.T) {
	t.Parallel()
	s, a, foe := pair(t, heroGUID(t, testDeps(t), "Mercy"), [3]float64{0, 0, 6})
	cooldown := func() *runtime.Var {
		for _, inst := range a.bodyScript.Comp.Instances() {
			if inst.Graph != nil && inst.Graph.Index == 0x6E {
				for _, v := range inst.Vars() {
					if v.ID == 61 {
						return v
					}
				}
			}
		}
		return nil
	}
	s.drive(0.3, actor{a, steady(input{})}, actor{foe, steady(input{})})
	v := cooldown()
	if v == nil {
		t.Fatal("no Guardian Angel cooldown variable #61 in graph 0x6E")
	}
	if len(v.Links) != 0 {
		t.Fatalf("idle: #61 still has %d link(s) at cooldown 0 (value %T %v)", len(v.Links), v.Value(), v.Value())
	}
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.1, actor{a, steady(input{buttons: btnUltimate})}, actor{foe, steady(input{})})
	s.drive(0.5, actor{a, steady(input{})}, actor{foe, steady(input{})})
	if got, ok := v.Value().(int); !ok || got != 0 || len(v.Links) != 0 {
		t.Fatalf("after Valkyrie's reset: #61 = %T %v with %d link(s), want the int 0 n58 wrote, unlinked", v.Value(), v.Value(), len(v.Links))
	}
}
