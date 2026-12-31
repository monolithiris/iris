// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/jamcodec"
)

// Catches: an All Heroes card of Uprising (mode 0x1A) not on the mission's graph 0xD28, on another difficulty than its own (#9948,
// which the waves and the yard's timer index), with the story's opening movie (n261 plays it only without #10186), or with a
// game setup that names the story (its mode, its ruleset, its four heroes as the team's roster).
func TestUprisingAllHeroesPlaysTheMissionAtItsCardsDifficulty(t *testing.T) {
	for difficulty, card := range []uint64{guidname.CardUprisingAllHeroesNormal, guidname.CardUprisingAllHeroesHard,
		guidname.CardUprisingAllHeroesExpert, guidname.CardUprisingAllHeroesLegendary} {
		a, players := uprisingCardBench(t, card, 2, false)
		if a.m.maps.ModeGUID != guidname.ModeUprisingAllHeroes || a.m.mode == nil || a.m.mode.Graph != 0xD28 {
			t.Fatalf("card %X: mode %X, its graph %v", card, a.m.maps.ModeGUID, a.m.mode)
		}
		if a.m.mode.Comp.Running(0x13A6) != nil {
			t.Errorf("card %X: the opening movie plays", card)
		}
		for _, p := range players {
			a.pick(p, guidname.HeroMoira) // no hero is one player's alone
		}
		a.run(0.2) // the second pick waits until the first is told to the team (Match.holdPick)
		a.uprisingToPlay(players)
		for _, p := range players {
			if !p.hasBody || p.hero.GUID != guidname.HeroMoira {
				t.Errorf("card %X: %s: body %v, hero %X", card, p.name, p.hasBody, p.hero.GUID)
			}
		}
		if v := a.m.mode.Inst.FindVar(expr.EntityScope, 9948, false); v == nil || expr.Int(v.Value()) != difficulty {
			t.Errorf("card %X: the difficulty #9948 is %v, want %d", card, v, difficulty)
		}
		if a.uprisingStep() != uprisingHacks {
			t.Errorf("card %X: the director is at %d", card, a.uprisingStep())
		}
		setups := 0
		for _, s := range a.boxes[players[0]].sent {
			if s.id != messages.GameStructID {
				continue
			}
			setups++
			setup := jamcodec.MessageAt(jamcodec.MessageAt(jamcodec.MessageAt(s.value, "+0x78"), "+0x0"), "+0x0")
			if mode, ruleset := jamcodec.UintAt(setup, "+0xB0"), jamcodec.UintAt(setup, "+0xA8"); mode != guidname.ModeUprisingAllHeroes || ruleset != guidname.RulesetUprisingAllHeroes {
				t.Errorf("card %X: the game setup names the mode %X and the ruleset %X", card, mode, ruleset)
			}
			for _, team := range jamcodec.ListAt(setup, "+0xC0") {
				if _, roster := team.(jamcodec.Message)["+0x62"]; roster {
					t.Errorf("card %X: a team of the game setup has a hero roster: %v", card, team)
				}
			}
		}
		if setups == 0 {
			t.Errorf("card %X: no game struct (20301) reached the player", card)
		}
	}
}

// Catches: a hero whom an All Heroes card refuses, forces a story skin on, or gives no body.
func TestEveryHeroPlaysUprisingAllHeroes(t *testing.T) {
	for _, hero := range testDeps(t).Heroes.All() {
		a, players := uprisingCardBench(t, guidname.CardUprisingAllHeroesNormal, 1, false)
		p := players[0]
		a.pick(p, hero.GUID)
		a.uprisingToPlay(players)
		a.run(1)
		if !p.hasBody || p.hero.GUID != hero.GUID || a.m.over() {
			t.Errorf("%s: body %v, plays %s, over %v", hero.Name, p.hasBody, p.hero.Name, a.m.over())
		}
		if skin := p.skinFor(hero.GUID); skin != p.skins[hero.GUID] {
			t.Errorf("%s: the skin %X is forced", hero.Name, skin.Theme)
		}
	}
}

// Catches: an All Heroes mission that cannot be won: its final yard (0xE05), reached by the director's own "next objective", must end
// in the players' win once its OR14s fall, and the mode graph must take the All Heroes win: the stat 0x4AD of "Replacements", not the
// story's 0x4AC (0xD28 n172), and no criterion of the story's, which Legendary meets (n163).
func TestUprisingAllHeroesIsWonOnceItsOR14sFall(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingAllHeroesLegendary, 2, true)
	a.uprisingToPlay(players)
	for range 4 {
		a.m.mode.Comp.SendMessage(uprisingNextObjective, nil, 0)
		a.run(1)
	}
	if a.uprisingStep() != uprisingFinal {
		t.Fatalf("the director is at %d, want the final yard", a.uprisingStep())
	}
	fallen := map[uint32]bool{}
	for elapsed := 0.0; elapsed < 180 && !a.m.over(); elapsed++ {
		a.keepAlive(players)
		a.run(1)
		for _, u := range a.uprisingUnits() {
			if u.Hero == guidname.HeroOrisa && !fallen[u.ID] {
				fallen[u.ID] = true
				a.takeUnit(u)
				break
			}
		}
	}
	if team, named := a.m.wonBy(); !a.m.over() || !named || team != 0 || a.m.stage() != 3 {
		t.Fatalf("over %v at stage %d, winner %d (%v), want the players' team 0", a.m.over(), a.m.stage(), team, named)
	}
	if len(fallen) != 4 {
		t.Errorf("%d OR14s fell, want 4", len(fallen))
	}
	for _, p := range players {
		if all, story := p.stats.Value(0x08600000000004AD), p.stats.Value(0x08600000000004AC); all != 1 || story != 0 {
			t.Errorf("%s: the wins are %v with every hero and %v in the story, want 1 and 0", p.name, all, story)
		}
	}
	for _, c := range criteriaOf(a, players[0]) {
		if c == 0x0D80000000002826 || c == 0x0D80000000002827 || c == 0x0D80000000002824 {
			t.Errorf("the win meets the story's criterion %X", c)
		}
	}
}
