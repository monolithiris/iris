// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"strings"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
)

// swapHost keeps whom the last switch of hero was for, and the hero.
type swapHost struct {
	gamehost.GameHost
	account, hero uint64
	difficulty    gamehost.Difficulty
}

func (h *swapHost) SwitchHero(ctx context.Context, account, hero uint64, difficulty ...gamehost.Difficulty) (bool, error) {
	h.account, h.hero, h.difficulty = account, hero, difficulty[0]
	return h.GameHost.SwitchHero(ctx, account, hero, difficulty...)
}

// .hero switches the admin, or the player of its match whose name starts with the last word. Catches: a hero of two words read as a hero
// and a player, a player of another match, a start two players share taken for one of them, and a difficulty taken for a player.
func TestTheHeroCommandTakesAPlayerOfTheMatch(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a, funky, funnel, away := f.login("Alpha"), f.login("Funky"), f.login("Funnel"), f.login("Faraway")
	f.h.Server.ChatCommands = func(who *accounts.Account) bool { return who == a.account }
	ctx := context.Background()
	f.h.Server.GameHeroes = f.h.Server.GameHeroes.WithSpawnable([]catalog.GameHero{
		{GUID: guidname.HeroHeavyAssault, Name: "Heavy Assault", Body: 0x0400000000001EBB, ByDifficulty: true},
		{GUID: guidname.HeroTrainingBot16B, Name: "Training Bot", Body: guidname.EntityTrainingBot16B},
	})
	host := &swapHost{GameHost: f.h.Server.Game}
	f.h.Server.Game = host
	if got := f.say(a, ".hero reaper funky"); got != "You are not in a match." {
		t.Errorf("in the menu: %q", got)
	}
	for card, players := range map[uint64][]*player{1: {a, funky, funnel}, 2: {away}} {
		var specs []gamehost.PlayerSpec
		for _, p := range players {
			specs = append(specs, gamehost.PlayerSpec{Account: p.account.ID, Name: p.account.Name})
		}
		if _, err := f.h.Game.CreateMatch(ctx, gamehost.MapSpec{TeamSizes: [2]int{6, 6}}, specs, card); err != nil {
			t.Fatal(err)
		}
		for _, p := range players {
			f.h.Game.Connect(p.account.ID)
		}
	}
	f.h.Server.LockState()
	funnel.account.Profile.PlayerName = "Whatever" // renamed: both names find it
	f.h.Server.UnlockState()
	for _, c := range []struct {
		text, reply string
		who         *player
		hero        uint64
	}{
		{".hero reaper", "You play Reaper now, or from your respawn if you are dead.", a, guidname.HeroReaper},
		{".hero wrecking ball", "You play Wrecking Ball now, or from your respawn if you are dead.", a, guidname.HeroWreckingBall},
		{".hero wrecking ball fun", "'fun' fits Funky, Whatever. Type more of the name.", nil, 0},
		{".hero wrecking ball FUNKY", "Funky plays Wrecking Ball now, or from the respawn if dead.", funky, guidname.HeroWreckingBall},
		{".hero reaper what", "Whatever plays Reaper now, or from the respawn if dead.", funnel, guidname.HeroReaper},
		{".hero reaper alp", "Alpha plays Reaper now, or from the respawn if dead.", a, guidname.HeroReaper},
		{".hero reaper far", "No player called 'far' in your match.", nil, 0},
		{".hero nohero funky", "No hero called 'nohero'.", nil, 0},
		{".hero 1ba funky legendary", "Funky plays Heavy Assault (Legendary) now, or from the respawn if dead.", funky, guidname.HeroHeavyAssault},
		{".hero heavy assault EXPERT", "You play Heavy Assault (Expert) now, or from your respawn if you are dead.", a, guidname.HeroHeavyAssault},
		{".hero 1ba", "You play Heavy Assault now, or from your respawn if you are dead.", a, guidname.HeroHeavyAssault},
		{".hero 16b funky hard", "The game gives Training Bot no stats by difficulty. Leave out hard.", nil, 0},
		{".hero reaper hard", "The game gives Reaper no stats by difficulty. Leave out hard.", nil, 0},
	} {
		host.account, host.hero, host.difficulty = 0, 0, 0
		reply := f.say(a, c.text)
		if reply != c.reply {
			t.Errorf("%s: %q, want %q", c.text, reply, c.reply)
		}
		want := uint64(0)
		if c.who != nil {
			want = c.who.account.ID
		}
		if host.account != want || host.hero != c.hero {
			t.Errorf("%s switched %X to %X, want %X to %X", c.text, host.account, host.hero, want, c.hero)
		}
		if asked := host.difficulty.String(); asked != "" != strings.Contains(reply, "("+asked+")") {
			t.Errorf("%s asked for the difficulty %q and answers %q", c.text, asked, reply)
		}
	}
}
