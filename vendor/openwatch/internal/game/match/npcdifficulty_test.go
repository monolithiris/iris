// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// talonStats are a unit's pools (health, armour, shields) and what a hit of its gun takes, Normal to Legendary. DATA: the body's own pools and
// those of 0x143A n3 to n21; the profile's 0x1961, two of which leave the Heavy Assault's gun in each shot.
var talonStats = map[uint64]struct {
	pools [4][3]float64
	hit   [4]float64
}{
	guidname.HeroTrooper:      {[4][3]float64{{200}, {200}, {200}, {200}}, [4]float64{1.6, 4, 6, 10}},
	guidname.HeroSniper:       {[4][3]float64{{300}, {450}, {500, 0, 100}, {400, 0, 400}}, [4]float64{40, 100, 150, 200}},
	guidname.HeroHeavyAssault: {[4][3]float64{{6000}, {7000}, {9000}, {11000}}, [4]float64{1.65, 5, 7.5, 10}},
}

// Catches: a difficulty that a command asks for lost on its way to the unit's pools or its gun, for a player, a bot or a bodyguard.
func TestAnNPCHasTheStatsOfTheDifficultyAskedFor(t *testing.T) {
	t.Parallel()
	for hero, want := range talonStats {
		for _, kind := range []string{"hero", "bot", "pocket"} {
			data, _ := testDeps(t).Spawnable.Get(hero)
			t.Run(data.Name+"_"+kind, func(t *testing.T) {
				t.Parallel()
				library := floorLibrary(t, practice([2]int{1, 1}))
				for i := range want.pools {
					difficulty := gamehost.Difficulty(i + 1)
					s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = library }, sceneHero{"Alpha", strikeHero, 0})
					p, m := s.order[0], s.a.m
					unit, held := p, input{}
					if kind == "hero" {
						m.SwitchHero(p, hero, difficulty)
						held = input{buttons: fireBit, held: true}
					} else {
						unit = spawnBotOf(t, s, p, hero, gamehost.BotOptions{Pocket: kind == "pocket", Difficulty: difficulty})
					}
					s.drive(1, actor{p, steady(input{})})
					foe := p
					if kind != "bot" {
						foe = spawnBotOf(t, s, p, heroGUID(t, testDeps(t), "Roadhog"), gamehost.BotOptions{Passive: true})
						s.placeFrom(foe, p, [3]float64{0, 0, 37})
					}
					s.placeFrom(p, p, [3]float64{0, 0, 30})
					if unit != p {
						s.placeFrom(unit, p, [3]float64{-3, 0, 0})
					}
					if v := m.combat.VitalsOf(unit); v.Most != want.pools[i] {
						t.Errorf("%v: pools %v, want %v", difficulty, v.Most, want.pools[i])
					}
					last, took := m.combat.VitalsOf(foe).Total(), 0.0
					for tick := 0; tick < 4*62 && took == 0; tick++ {
						s.drive(0.016, actor{p, steady(held)})
						took = last - m.combat.VitalsOf(foe).Total()
					}
					if share := took / want.hit[i]; share < 0.99 || math.Abs(share-math.Round(share)) > 0.01 || share > 4.01 {
						t.Errorf("%v: its first hit took %.2f, want %.2f a ray", difficulty, took, want.hit[i])
					}
				}
			})
		}
	}
}

// Catches: a difficulty lost at a respawn, kept for a later NPC, or one that needs a hero change to be another.
func TestAPlayersNPCKeepsItsDifficultyUntilAnotherIsAskedFor(t *testing.T) {
	t.Parallel()
	s, p := botScene(t, chargeHero)
	m, idle := s.a.m, actor{p, steady(input{})}
	health := func(want float64, when string) {
		t.Helper()
		s.drive(1, idle)
		if got := m.combat.VitalsOf(p).Most[0]; got != want {
			t.Fatalf("%s: %.0f health, want %.0f", when, got, want)
		}
	}
	m.SwitchHero(p, guidname.HeroHeavyAssault, 4)
	health(11000, "Legendary")
	body := p.body
	if !m.combat.KillByWorld(p) {
		t.Fatal("the world's kill did not land")
	}
	for i := 0; i < 25*62 && (p.body == body || m.combat.IsDead(p)); i++ {
		s.drive(0.016, idle)
	}
	health(11000, "after the respawn")
	m.SwitchHero(p, guidname.HeroHeavyAssault, 2)
	health(7000, "Hard, asked for in the body")
	m.SwitchHero(p, strikeHero)
	s.drive(1, idle)
	m.SwitchHero(p, guidname.HeroHeavyAssault)
	health(6000, "none asked for")
}

// Catches: a mission whose own difficulty wins over the one asked for, or that loses its own.
func TestAnAskedDifficultyGoesBeforeTheMissions(t *testing.T) {
	t.Parallel()
	a, p := retributionBench(t, guidname.CardRetributionAllHeroesNormal)
	for difficulty, want := range map[gamehost.Difficulty]float64{0: 6000, 3: 9000} {
		info, err := a.m.SpawnBot(p, guidname.HeroHeavyAssault, gamehost.BotOptions{Pocket: true, Difficulty: difficulty})
		if err != nil {
			t.Fatal(err)
		}
		a.run(0.5)
		i := slices.IndexFunc(a.m.heroBots(), func(b *Player) bool { return b.entity == info.Entity })
		if got := a.m.combat.VitalsOf(a.m.heroBots()[i]).Most[0]; got != want {
			t.Errorf("a bodyguard of the difficulty %q in a Normal mission has %.0f health, want %.0f", difficulty, got, want)
		}
	}
}
