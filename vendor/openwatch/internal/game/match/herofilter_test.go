// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/script/runtime"
)

// Catches: CanUse ignoring the player's "Filter categories" states (STUStatescriptStateHeroSelect), or asking them in another order than
// CanUseHero (refused category, refused hero, the only-list, the allowed list; the first state that decides answers,
// and one that allows passes over the team's hero lists), or keeping a state after its end.
func TestCanUseAsksThePlayersHeroFilters(t *testing.T) {
	t.Parallel()
	a := newBench(t, practice([2]int{1, 0}))
	p := a.join(1, "blue", 0)
	f := controllerFacts{m: a.m}
	all := a.m.deps.Heroes.All()
	var usable []uint64
	for _, h := range all {
		if f.CanUse(p.entity, h.GUID) {
			usable = append(usable, h.GUID)
		}
	}
	if len(usable) < 2 {
		t.Fatalf("%d usable heroes in the Practice Range, want 2 or more", len(usable))
	}
	hero, other := usable[0], usable[1]
	var block, only runtime.State
	f.SetHeroFilter(p.entity, &block, &heroselect.Filter{Block: []uint64{hero}})
	if f.CanUse(p.entity, hero) || !f.CanUse(p.entity, other) {
		t.Fatalf("blocked %X: CanUse %v, other %X: %v", hero, f.CanUse(p.entity, hero), other, f.CanUse(p.entity, other))
	}
	f.SetHeroFilter(p.entity, &only, &heroselect.Filter{Only: []uint64{hero}})
	if f.CanUse(p.entity, hero) || f.CanUse(p.entity, other) {
		t.Fatalf("with the only-list second: %X %v, %X %v; want both refused", hero, f.CanUse(p.entity, hero), other, f.CanUse(p.entity, other))
	}
	f.SetHeroFilter(p.entity, &block, nil)
	if !f.CanUse(p.entity, hero) || f.CanUse(p.entity, other) {
		t.Fatalf("only-list alone: %X %v, %X %v; want only %X", hero, f.CanUse(p.entity, hero), other, f.CanUse(p.entity, other), hero)
	}
	f.SetHeroFilter(p.entity, &only, &heroselect.Filter{BlockCategories: []uint64{f.RoleOf(other)}})
	if f.CanUse(p.entity, other) {
		t.Fatalf("%X of a refused category %X is usable", other, f.RoleOf(other))
	}
	f.SetHeroFilter(p.entity, &only, nil)
	if p.heroFilters.Len() != 0 || !f.CanUse(p.entity, other) {
		t.Fatalf("after the ends: %d filters, CanUse %X %v", p.heroFilters.Len(), other, f.CanUse(p.entity, other))
	}
}
