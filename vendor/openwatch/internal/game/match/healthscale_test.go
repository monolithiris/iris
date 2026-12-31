// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"math"
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Catches: Total Mayhem's heroes at their usual health and Glass Cannon's at full (the scale was read in custom games alone). DATA: 0x2537
// in the rulesets 0x0FD...37, 38 and F9, the only ones of the install that set it.
func TestACardsRulesetScalesItsPlayersHealth(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		card  uint64
		game  catalog.GameMap
		scale float64
	}{
		{"Total Mayhem, hybrid", 0x0630000000000001, catalog.GameMap{MapGUID: guidname.MapKingsRow, ModeGUID: guidname.ModeHybrid, TeamSizes: [2]int{6, 6}}, 2},
		{"Total Mayhem, escort", 0x0630000000000001, catalog.GameMap{MapGUID: guidname.MapDorado, ModeGUID: guidname.ModeEscort, TeamSizes: [2]int{6, 6}}, 2},
		{"Glass Cannon", guidname.CardGlassCannon, catalog.GameMap{MapGUID: guidname.MapKingsRowArchives, ModeGUID: guidname.ModeUprisingAllHeroes, TeamSizes: [2]int{4, 0}}, 0.35},
		{"Quick Play", guidname.CardQuickPlay, catalog.GameMap{MapGUID: guidname.MapKingsRow, ModeGUID: guidname.ModeHybrid, TeamSizes: [2]int{6, 6}}, 1},
	} {
		a := newBenchCard(t, c.game, c.card, nil)
		p := a.join(1, "A", 0)
		a.spawn(p)
		a.pick(p, strikeHero)
		a.run(1)
		base := a.m.deps.Pools.Body(strikeHero)
		want := c.scale * (base.Health + base.Armour + base.Shields)
		if got := sumPools(p.pools()); got != want {
			t.Errorf("%s: health %v, want %v", c.name, got, want)
		}
	}
}

// Catches: a mode's Health that reaches a hero's own pools and nothing else: D.Va's mech, a barrier and an ability's shields at their usual
// amounts in Total Mayhem, and a barrier that stands at half its meter there. DATA: the graphs divide by the scale where an amount is to stay
// (0x0096 n3, 0x2A2F n17), so the engine gives every pool times it (nodes.healthPool).
func TestTheHealthScaleReachesEveryPool(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		hero  string
		in    input
		scale float64
	}{
		{"D.Va", input{}, 2}, {"Reinhardt", input{buttons: btnSecondary, held: true}, 2}, {"Winston", input{buttons: zBtnE}, 2},
		{"Orisa", input{buttons: zBtnE}, 2}, {"Brigitte", input{buttons: btnSecondary, held: true}, 2}, {"Lúcio", input{buttons: btnUltimate}, 2},
		{"Doomfist", input{buttons: btnUltimate}, 2}, {"D.Va", input{}, 0.35},
	} {
		t.Run(c.hero, func(t *testing.T) {
			t.Parallel()
			usual, scaled := poolsSeen(t, c.hero, c.in, 1), poolsSeen(t, c.hero, c.in, c.scale)
			if len(usual) == 0 || len(usual) != len(scaled) {
				t.Fatalf("pools %v at the usual health and %v at %v times it", usual, scaled, c.scale)
			}
			for what, most := range usual {
				t.Logf("%s: %v, scaled %v", what, most, scaled[what])
				for i := range most {
					if math.Abs(scaled[what][i]-c.scale*most[i]) > 0.01 {
						t.Errorf("%s: %v at the usual health, %v at %v times it", what, most, scaled[what], c.scale)
						break
					}
				}
			}
		})
	}
}

// poolsSeen are the most pools of each kind, and then what they hold, that a hero's body and each made entity had while the hero did in for a
// second, under a mode with the Health.
func poolsSeen(t *testing.T, hero string, in input, health float64) map[string][6]float64 {
	t.Helper()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) {
		d.Collision = modelFloorLibrary(t, practice(sizes))
		d.Settings.Rules = map[int]expr.Value{healthKey: health}
	}, sceneHero{"Alpha", heroNamed(t, hero), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(foe, a, [3]float64{30, 0, 0})
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	seen := map[string][6]float64{}
	look := func(what string, entity uint32) {
		v := s.a.m.combat.Vitals(entity)
		if v == nil {
			return
		}
		most := seen[what]
		for i := range 3 {
			most[i], most[3+i] = max(most[i], v.Most[i]), max(most[3+i], v.Now[i])
		}
		if most != ([6]float64{}) {
			seen[what] = most
		}
	}
	s.drive(1, actor{a, steady(input{held: true})}, actor{foe, steady(input{})})
	for i := range 100 {
		now := in
		if !in.held && i > 2 {
			now = input{held: true}
		}
		s.drive(0.016, actor{a, steady(now)}, actor{foe, steady(input{})})
		look("the hero", a.body)
		for _, e := range s.madeAll() {
			if e.Master == a.entity {
				look(fmt.Sprintf("entity %04X", e.Definition&0xFFFF), e.ID)
			}
		}
	}
	return seen
}
