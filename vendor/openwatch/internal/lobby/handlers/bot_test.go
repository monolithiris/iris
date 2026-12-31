// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
)

// botHost is a game host that keeps the bot calls it is given and answers them as a match with one bot at a time would.
type botHost struct {
	gamehost.GameHost
	mu       sync.Mutex
	spawned  []uint64
	options  []gamehost.BotOptions
	puppets  int
	removals int
	active   bool
	err      error
}

func (h *botHost) SpawnBot(_ context.Context, _, hero uint64, options ...gamehost.BotOptions) (gamehost.Bot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.err != nil {
		return gamehost.Bot{}, h.err
	}
	h.spawned = append(h.spawned, hero)
	h.options = append(h.options, options...)
	h.active = len(options) > 0 && options[0].Puppet
	return gamehost.Bot{Entity: uint32(len(h.spawned)), Name: "The Bot"}, nil
}

func (h *botHost) Puppet(context.Context, uint64) (gamehost.Puppeting, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.puppets++
	if h.err != nil {
		return gamehost.Puppeting{}, h.err
	}
	h.active = !h.active
	return gamehost.Puppeting{Active: h.active, Bot: gamehost.Bot{Name: "The Bot"}}, nil
}

func (h *botHost) RemoveBot(context.Context, uint64) (gamehost.Bot, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.removals++
	if h.err != nil {
		return gamehost.Bot{}, h.err
	}
	return gamehost.Bot{Name: "The Bot"}, nil
}

// The bot commands pick the hero by name, prefix, GUID or the last three hex digits (an NPC too), say what a name that fits two
// heroes fits, list the catalog by pages, and reach the game host with the options typed after the hero.
func TestTheBotCommandsPickHeroesAndPassTheirOptions(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	f.h.Server.GameHeroes = f.h.Server.GameHeroes.WithSpawnable([]catalog.GameHero{
		{GUID: guidname.HeroNulltrooper, Name: "Nulltrooper", Body: 0x0400000000000179, ByDifficulty: true},
		{GUID: guidname.HeroTrainingBot16B, Name: "Training Bot", Body: guidname.EntityProp16B},
		{GUID: guidname.HeroFriendlyBot16C, Name: "Training Bot", Body: 0x040000000000016C},
	})
	host := &botHost{GameHost: f.h.Server.Game}
	f.h.Server.Game = host
	for _, c := range []struct{ text, reply string }{
		{".bot reaper", "The Bot spawned on the enemy team, in front of you."},
		{".bot 179 self 1", "The Bot spawned on your team, in front of you. You control it; use .puppet to return."},
		{".bot Nulltrooper -self", "The Bot spawned on the enemy team, in front of you."},
		{".BOT Nobody", "No hero called 'Nobody'."},
		{".bot", "Use .bot <hero/NPC name, unique prefix, GUID or three hex digits> [self|-self] [difficulty] [0|1]. Default: enemy team; 1 controls the bot. A difficulty (normal, hard, expert, legendary) gives a mission's unit its stats there. Use .bot list for IDs; .bot remove to remove the aimed-at or controlled bot."},
		{".puppet", "You control The Bot. Your hero stays frozen; use .puppet to return."},
		{".puppet", "You control your original hero again."},
		{".puppet now", "Aim at a hero bot and use .puppet. Repeat .puppet to return to your hero."},
		{".bot remove", "The Bot removed."},
		{".pocket nulltrooper", "The Bot guards you now. .bots off takes it away."},
		{".pocket", "Use .pocket <hero> [difficulty]: an ally that follows you, fights, and heals you first. .bots off takes it away."},
		{".ally nulltrooper", "The Bot fights for your team now, on its own. .bots off takes it away."},
		{".ally", "Use .ally <hero> [difficulty]: an ally that goes after the enemies and the objective on its own; a support heals first. .bots off takes it away."},
	} {
		if got := f.say(a, c.text); got != c.reply {
			t.Errorf("%s: %q, want %q", c.text, got, c.reply)
		}
	}
	for _, command := range []string{".bot", ".pocket", ".hero"} {
		if got := f.say(a, command+" Training Bot"); !strings.Contains(got, "'Training Bot' matches: Training Bot (16B), Training Bot (16C).") {
			t.Errorf("%s with an ambiguous name: %q", command, got)
		}
	}
	if got := f.say(a, ".bot re"); !strings.Contains(got, "matches:") {
		t.Errorf("an ambiguous prefix: %q", got)
	}
	if got := f.say(a, ".bot list"); !strings.HasPrefix(got, "Bot catalog 1/") {
		t.Errorf("the first page: %q", got)
	}
	if got := f.say(a, ".bot list 99"); !strings.HasPrefix(got, "Choose .bot list 1 through ") {
		t.Errorf("a page past the end: %q", got)
	}
	if got := f.say(a, ".bot list x"); got != "Use .bot list [page]." {
		t.Errorf("a page that is no number: %q", got)
	}
	for _, c := range []struct {
		text, reply string
		options     gamehost.BotOptions
	}{
		{".bot 179 expert", "The Bot (Expert) spawned on the enemy team, in front of you.", gamehost.BotOptions{Difficulty: 3}},
		{".bot 179 Legendary self", "The Bot (Legendary) spawned on your team, in front of you.", gamehost.BotOptions{Team: gamehost.BotSelf, Difficulty: 4}},
		{".bot 179 -self hard 0", "The Bot (Hard) spawned on the enemy team, in front of you.", gamehost.BotOptions{Difficulty: 2}},
		{".pocket 179 legendary", "The Bot (Legendary) guards you now. .bots off takes it away.", gamehost.BotOptions{Pocket: true, Difficulty: 4}},
		{".ally nulltrooper normal", "The Bot (Normal) fights for your team now, on its own. .bots off takes it away.", gamehost.BotOptions{Ally: true, Difficulty: 1}},
		{".bot reaper legendary", "The game gives Reaper no stats by difficulty. Leave out legendary.", gamehost.BotOptions{}},
	} {
		n := len(host.options)
		if got := f.say(a, c.text); got != c.reply {
			t.Errorf("%s: %q, want %q", c.text, got, c.reply)
		}
		if passed := host.options[n:]; c.options != (gamehost.BotOptions{}) && (len(passed) != 1 || passed[0] != c.options) || c.options == (gamehost.BotOptions{}) && len(passed) != 0 {
			t.Errorf("%s passed %+v, want %+v", c.text, passed, c.options)
		}
	}
	host.mu.Lock()
	defer host.mu.Unlock()
	host.spawned, host.options = host.spawned[:5], host.options[:5]
	if len(host.spawned) != 5 || host.spawned[0] != guidname.HeroReaper || host.spawned[1] != guidname.HeroNulltrooper || host.spawned[2] != guidname.HeroNulltrooper {
		t.Errorf("the heroes asked for: %X", host.spawned)
	}
	if o := host.options; len(o) != 5 || o[4] != (gamehost.BotOptions{Ally: true}) || o[0] != (gamehost.BotOptions{}) || o[1] != (gamehost.BotOptions{Team: gamehost.BotSelf, Puppet: true}) || o[2] != (gamehost.BotOptions{}) {
		t.Errorf("the options passed: %+v", o)
	}
	if host.puppets != 2 || host.removals != 1 {
		t.Errorf("%d puppet calls and %d removals, want 2 and 1", host.puppets, host.removals)
	}
}

// boostHost keeps what the boost and heal commands asked for.
type boostHost struct {
	gamehost.GameHost
	boosts []gamehost.Boost
	names  []string
	share  float64
}

func (h *boostHost) ToggleBoost(_ context.Context, _ uint64, boost gamehost.Boost, name string) (gamehost.Boosted, error) {
	if name == "Nobody" {
		return gamehost.Boosted{}, gamehost.ErrNoPlayer
	}
	h.boosts, h.names = append(h.boosts, boost), append(h.names, name)
	if name == "" {
		name = "Alpha"
	}
	return gamehost.Boosted{Player: name, On: len(h.boosts) != 2}, nil
}

func (h *boostHost) HealPlayer(_ context.Context, _ uint64, share float64) (gamehost.Health, error) {
	h.share = share
	return gamehost.Health{Total: 200, Most: 200}, nil
}

// Catches: a boost or heal command that asks the game server for another boost or player, or answers what it did not do.
func TestTheBoostCommandsAskTheGameServer(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	host := &boostHost{GameHost: f.h.Server.Game}
	f.h.Server.Game = host
	for _, c := range []struct{ text, reply string }{
		{".nano", "Nano Boost is on for Alpha. Use the command again to take it off."},
		{".nano", "Nano Boost is off for Alpha."},
		{".nano Bravo", "Nano Boost is on for Bravo. Use the command again to take it off."},
		{".nano Nobody", "No player called 'Nobody' in your match."},
		{".dmgboost", "The damage boost is on for Alpha. Use the command again to take it off."},
		{".supercharge", "The Supercharger is on for Alpha. Use the command again to take it off."},
		{".lamp", "The Amplification Matrix is on for Alpha. Use the command again to take it off."},
		{".nocd", "No cooldowns is on for Alpha. Use the command again to take it off."},
		{".infult", "Infinite ultimate is on for Alpha. Use the command again to take it off."},
		{".infammo", "Infinite ammo is on for Alpha. Use the command again to take it off."},
		{".norecoil", ".norecoil is disabled in release builds (client memory patching is not shipped in openwatch.dll)."},
		{".lamp Bravo", "Use .lamp alone: it is for your own hero."},
		{".heal", "Your health is 200 of 200."},
	} {
		if got := f.say(a, c.text); got != c.reply {
			t.Errorf("%s: %q, want %q", c.text, got, c.reply)
		}
	}
	want := []gamehost.Boost{gamehost.BoostNano, gamehost.BoostNano, gamehost.BoostNano, gamehost.BoostDamage, gamehost.BoostSupercharge, gamehost.BoostLamp, gamehost.BoostNoCooldown, gamehost.BoostUltimate, gamehost.BoostAmmo}
	if !slices.Equal(host.boosts, want) || !slices.Equal(host.names, []string{"", "", "Bravo", "", "", "", "", "", ""}) || host.share != 1 {
		t.Errorf("asked for %v of %q and a heal of %v", host.boosts, host.names, host.share)
	}
}

// The refusals of the bot commands say what is wrong in the player's terms, and .hero takes an NPC too.
func TestTheBotCommandsAnswerTheirRefusals(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	f.h.Server.GameHeroes = f.h.Server.GameHeroes.WithSpawnable([]catalog.GameHero{
		{GUID: guidname.HeroNulltrooper, Name: "Nulltrooper", Body: 0x0400000000000179},
		{GUID: guidname.HeroTrainingBot16B, Name: "Still One", Body: guidname.EntityProp16B, NoMover: true},
	})
	host := &botHost{GameHost: f.h.Server.Game}
	f.h.Server.Game = host
	for _, c := range []struct {
		err   error
		text  string
		reply string
	}{
		{gamehost.ErrNoBot, ".puppet", "Aim at a living hero bot first."},
		{gamehost.ErrBotBusy, ".puppet", "That bot is already controlled by another player."},
		{gamehost.ErrDead, ".bot reaper 1", "You need a living hero first."},
		{gamehost.ErrBotTeam, ".bot reaper", "Use .bot <hero/NPC name"},
		{gamehost.ErrNotPlaying, ".bot remove", "You are not in a match."},
		{gamehost.ErrNoTests, ".puppet", "Your match takes no test commands."},
		{gamehost.ErrTooManyBots, ".bot reaper", "The match takes no more bots"},
	} {
		host.mu.Lock()
		host.err = c.err
		host.mu.Unlock()
		if got := f.say(a, c.text); !strings.HasPrefix(got, c.reply) {
			t.Errorf("%v on %s: %q, want %q", c.err, c.text, got, c.reply)
		}
	}
	if got := f.say(a, ".hero nulltrooper"); got != "You are not in a match." {
		t.Errorf(".hero does not know the NPC: %q", got)
	}
	if got := f.say(a, ".hero still one"); got != "Still One cannot move, so it can only be a bot." {
		t.Errorf(".hero took an NPC with no mover: %q", got)
	}
}
