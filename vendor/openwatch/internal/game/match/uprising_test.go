// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches: the data refusing Uprising's story (its loading waits for its mode graph, which the server runs), the mode graph 0xD28
// not running, the story card offering another hero than its ruleset's four, a forced skin lost, or Uprising's players not
// picking in the line-up (the mission controller's frame, heroselect.Mission, as the earlier restoration plays every mission).
func TestUprisingIsHostedWithItsGraphAndTheStoryHeroesOnly(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryHard, 1, false)
	if a.m.mode == nil || a.m.mode.Graph != 0xD28 {
		t.Fatal("the mode graph D28 does not run")
	}
	if a.m.waves == nil || a.m.waves.mission.Difficulty != 2 {
		t.Fatalf("the mission %+v", a.m.waves)
	}
	if !a.m.controller.Mission || !a.m.lineUps() {
		t.Error("Uprising's players do not pick in the line-up")
	}
	for _, hero := range []uint64{guidname.HeroTracer, guidname.HeroMercy, guidname.HeroTorbjorn, guidname.HeroReinhardt} {
		if !a.m.heroAllowed(0, hero) {
			t.Errorf("the story hero %X is refused", hero)
		}
	}
	if a.m.heroAllowed(0, guidname.HeroMoira) {
		t.Error("the story card lets a player pick a hero it does not offer")
	}
	if skin := players[0].skinFor(guidname.HeroTracer); skin.Theme != int(guidname.SkinThemeTracerUprising) {
		t.Errorf("Tracer's skin %X", skin.Theme)
	}
}

// Catches: the mission not reaching its play stage from the hero select (0xD28's stage 1 counts the picks the players' controllers
// broadcast, 0x68E, or #8613 once the whole team picked; then the countdown #1303 and stage 2), or a player with no body of his
// pick once it plays (the line-up gives the bodies as the mode graph plays).
func TestUprisingPlaysOnceItsPlayersPicked(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 2, false)
	a.uprisingToPlay(players)
	for _, p := range players {
		if !p.hasBody || !a.m.heroAllowed(0, p.hero.GUID) {
			t.Errorf("%s: body %v, hero %X", p.name, p.hasBody, p.hero.GUID)
		}
	}
	if players[0].hero.GUID == players[1].hero.GUID {
		t.Error("two players play the same story hero")
	}
	a.run(1)
	if a.uprisingStep() != uprisingHacks || a.m.mode.Comp.Running(0xD48) == nil {
		t.Errorf("the director is at %d, the hacks run %v", a.uprisingStep(), a.m.mode.Comp.Running(0xD48) != nil)
	}
}

// Catches: an ally bot (admin bot NAME HERO ally, how the owner plays the mission alone with teammates) playing a hero the story
// card does not offer, or one a teammate has: it takes a free story hero of the ruleset's four and fights on the player's team.
func TestUprisingsAllyBotTakesAFreeStoryHero(t *testing.T) {
	a, players := uprisingCardBench(t, guidname.CardUprisingStoryNormal, 1, false)
	a.uprisingToPlay(players)
	p := players[0]
	bot, err := a.m.SpawnBot(p, guidname.HeroSoldier76, gamehost.BotOptions{Team: gamehost.BotSelf})
	if err != nil {
		t.Fatal(err)
	}
	var ally *Player
	for _, o := range a.m.players {
		if o.entity == bot.Entity {
			ally = o
		}
	}
	if ally == nil || ally.team != p.team || !a.m.heroAllowed(p.team, ally.hero.GUID) || ally.hero.GUID == p.hero.GUID {
		t.Fatalf("the ally plays %s on team %d; want a story hero other than the player's %s, on his team", bot.Hero, bot.Team, p.hero.Name)
	}
}
