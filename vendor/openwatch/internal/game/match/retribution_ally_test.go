// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/bodyscript"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches (the owner's run, alone with god mode): an Assassin's pin holds until its victim is dead or her AI lets go, which
// 0x1158 n20 does once her health is 0.4 of her most below where the pin began (archives.PinLetGo): only a teammate's hits do
// that, so a lone player was pinned for good. An ally bot (admin bot ... ally) plays one of the story's free heroes, not the
// hero asked for when the card does not offer it or a teammate has it, and its fire frees the pinned player.
func TestAnAllyBotTakesAFreeStoryHeroAndFreesAPinnedPlayer(t *testing.T) {
	a, p := collisionBench(t, guidname.CardRetributionStoryNormal)
	setSwitches(a, map[string]string{bodyscript.EnvGodMode: "on"})
	a.pick(p, guidname.HeroReaper)
	a.runToPlay()
	u := unitAt(a, p, guidname.HeroAssassin, 2)
	pinned := func() bool {
		in := p.bodyScript.Comp.Running(0x1177)
		return in != nil && in.State(36) != nil && in.State(36).Active
	}
	a.live(3, p)
	if !pinned() {
		t.Fatal("the Assassin did not pin the player")
	}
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
	if ally == nil || ally.team != p.team || !slices.Contains(archives.StoryHeroes, ally.hero.GUID) || ally.hero.GUID == p.hero.GUID {
		t.Fatalf("the ally plays %s on team %d; want a story hero other than the player's %s, on his team", bot.Hero, bot.Team, p.hero.Name)
	}
	for end := a.now + 20; a.now < end && pinned(); {
		a.live(0.5, p)
	}
	if pinned() {
		t.Fatalf("the ally's fire did not free the pinned player (the Assassin's pools %v)", a.m.combat.VitalsAt(u.ID).Now)
	}
}
