// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"
	"time"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// quickPlayPressBench is a playing Eichenwalde Quick Play match (card 0xED, as the live achievement runs, with the map's
// collision) with the player as Genji at the live runs' spot by the payload, where the team's controller graph runs for
// every bot put in.
func quickPlayPressBench(t *testing.T) (*bench, *Player) {
	t.Helper()
	gamedatatest.Game(t) // Eichenwalde's collision is built from the install: without one it never comes
	deps := testDeps(t)
	game, ok := deps.Maps.Find(guidname.MapEichenwalde, guidname.ModeHybrid, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Eichenwalde hybrid in the map list")
	}
	lib, err := installedLibrary(t)
	if err != nil {
		t.Fatal(err)
	}
	a := newBenchCard(t, game, 0xED, serverOnly(func(d *Deps) { d.Collision = lib }))
	// the map's collision loads in the background (WorldWhenReady): a match that plays before it ends has no floor, and the
	// player teleported below falls through the map
	for i := 0; i < 12000 && a.m.baseWorld() == nil; i++ { // 8 s alone; beside the gate's other packages more than 30 s
		time.Sleep(10 * time.Millisecond)
	}
	if a.m.baseWorld() == nil {
		t.Fatal("no collision for Eichenwalde")
	}
	p := a.join(1, "Tester", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroGenji)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	if !p.hasBody {
		t.Fatal("no body of the pick")
	}
	for i := 0; i < 120*62 && !a.m.modePlay.playing; i++ {
		a.step()
	}
	if !a.m.modePlay.playing {
		t.Fatal("the match never plays")
	}
	a.run(1)
	if err := a.m.Teleport(p, [3]float64{14, 6.2, -72}); err != nil {
		t.Fatal(err)
	}
	a.run(1)
	return a, p
}

// putPassiveEnemy puts a passive enemy bot of the hero at a spot and waits for its body.
func putPassiveEnemy(t *testing.T, a *bench, p *Player, hero uint64, at [3]float64) *Player {
	t.Helper()
	info, err := a.m.SpawnBot(p, hero, gamehost.BotOptions{Team: gamehost.BotEnemy, Passive: true, Place: &gamehost.BotPlace{At: &at}})
	if err != nil {
		t.Fatal(err)
	}
	var bot *Player
	for _, b := range a.m.heroBots() {
		if b.entity == info.Entity {
			bot = b
		}
	}
	for i := 0; i < 10*62 && !bot.hasBody; i++ {
		a.step()
	}
	if !bot.hasBody {
		t.Fatal("the bot has no body")
	}
	a.run(1)
	return bot
}

// Live (2026-11-21, Eichenwalde Quick Play): bot-ult and bot-press 0x20 on a passive Reaper seemed to start no Death Blossom,
// and a passive Pharah pressed 0x01 hurt no one. Both bots stood 10 to 14 m off with the payload (map object 0x8000040f)
// between them and the player: the Pharah's rockets ended on it (3 fired in 2 s, server side) and the blossom's 8 m never
// reached. Catches: a passive bot's press not reaching its hero's graphs in a team mode whose controller graph runs (the
// ultimate stays charged), the ultimate cast without its charge, and the press's log not telling a line the map blocks.
func TestAPassiveQuickPlayBotCastsItsUltimateOnAPressAndTellsABlockedLine(t *testing.T) {
	t.Parallel()
	a, p := quickPlayPressBench(t)
	reaper := putPassiveEnemy(t, a, p, guidname.HeroReaper, [3]float64{14, 6.2, -77})
	_, script := reaper.steered()
	cast := func(press bool) (float64, float64) {
		t.Helper()
		before, full := ultCharge(script), healthNow(a, p)
		if press {
			if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: gamehost.BotWhich{Entity: uint32(reaper.entity)}, Buttons: 0x20, Ticks: 60}); err != nil {
				t.Fatal(err)
			}
		}
		a.run(2)
		return before - ultCharge(script), full - healthNow(a, p)
	}
	if spent, taken := cast(true); spent > 0 || taken > 0 {
		t.Fatalf("an uncharged Reaper's press spent %.0f charge and took %.0f: an ultimate cast without its charge", spent, taken)
	}
	if _, err := a.m.FillBotUltimate(p, gamehost.BotWhich{Team: gamehost.WhichEnemy}, 1); err != nil {
		t.Fatal(err)
	}
	a.run(0.5)
	if spent, taken := cast(false); spent > 0 || taken > 0 {
		t.Fatalf("a charged Reaper with no press spent %.0f and took %.0f", spent, taken)
	}
	spent, taken := cast(true)
	if spent < 2000 || taken <= 0 {
		t.Fatalf("the pressed Reaper's Death Blossom: %.0f charge spent, %.0f taken from the player 5 m away; want the cost and a hit", spent, taken)
	}
	if !a.m.pressLineClear(reaper, p) {
		t.Error("the line from the Reaper 5 m in front is called blocked")
	}
	pharah := putPassiveEnemy(t, a, p, guidname.HeroPharah, [3]float64{3.9, 5.7, -81.8}) // the live spot, behind the payload
	if a.m.pressLineClear(pharah, p) {
		t.Error("the line from the Pharah behind the payload is called clear")
	}
}
