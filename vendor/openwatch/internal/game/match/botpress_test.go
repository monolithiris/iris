// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"errors"
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// botPressBench is a Practice Range bench with the player as Tracer in their body, put on the open floor out of the spawn
// room (its walls stand between the player and a bot pushed out of the room).
func botPressBench(t *testing.T) (*bench, *Player) {
	t.Helper()
	a := newBenchWith(t, practice([2]int{1, 0}), func(*Deps) {})
	p := a.join(1, "blue", 0)
	a.spawn(p)
	a.pick(p, guidname.HeroTracer)
	for i := 0; i < 30*62 && !p.hasBody; i++ {
		a.step()
	}
	if !p.hasBody {
		t.Fatal("no body of the pick")
	}
	if err := a.m.Teleport(p, [3]float64{52, 1, 25}); err != nil {
		t.Fatalf("teleport: %v", err)
	}
	a.run(5)
	return a, p
}

// spawnTestBot puts a passive bot of the named hero 6 m in front of the bench's player (passive: no AI, so only a press makes it act) and waits for its body.
func spawnTestBot(t *testing.T, a *bench, p *Player, name string, team gamehost.BotTeam) *Player {
	t.Helper()
	hero, ok := a.m.spawnable().Find(name)
	if !ok {
		t.Fatalf("no spawnable %q", name)
	}
	info, err := a.m.SpawnBot(p, hero.GUID, gamehost.BotOptions{Team: team, Passive: true, Place: &gamehost.BotPlace{At: &[3]float64{51.5, 1, 19}}})
	if err != nil {
		t.Fatalf("spawn %s: %v", name, err)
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
		t.Fatalf("%s bot has no body", name)
	}
	a.run(1)
	return bot
}

// Catches: a bot press was only PressWithAllyBot (the first ally bot, facing the player). PressWithBot picks an enemy bot,
// and its body's statescript takes the press as a player's: an enemy Lucio's Soundwave (secondary fire, 0x02) hurts the
// player in front of it, while the same passive bot with no press never does.
func TestAnEnemyBotsPressedSoundwaveHurtsThePlayer(t *testing.T) {
	t.Parallel()
	a, p := botPressBench(t)
	spawnTestBot(t, a, p, "Lúcio", gamehost.BotEnemy)
	full := healthNow(a, p)
	a.run(62)
	if h := healthNow(a, p); h != full {
		t.Fatalf("a passive Lucio with no press hurt the player: %.1f of %.1f", h, full)
	}
	if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: gamehost.BotWhich{Team: gamehost.WhichEnemy}, Buttons: 0x02, Ticks: 10}); err != nil {
		t.Fatalf("press: %v", err)
	}
	hurt := -1
	for i := 0; i < 2*62 && hurt < 0; i++ {
		a.step()
		if healthNow(a, p) < full {
			hurt = i
		}
	}
	if hurt < 0 {
		t.Fatalf("the pressed Soundwave never hurt the player in 2 s (health %.1f)", healthNow(a, p))
	}
	t.Logf("Soundwave hurt the player %d ticks after the press: %.1f -> %.1f", hurt, full, healthNow(a, p))
}

// Catches: a pressed bot aimed at half the target's eye height over its feet. Sigma floats over his capsule, so a Soldier
// bot's stream passed under his hit volumes (live 2026-11-17: 0 hits on a player Sigma in 6 runs, while a player's own fire
// at a Sigma bot landed). The press aims at the middle of the target's hit volumes.
func TestAPressedBotsFireMeetsAFloatingSigma(t *testing.T) {
	t.Parallel()
	a, p := botPressBench(t)
	sigma, ok := a.m.spawnable().Find("Sigma")
	if !ok {
		t.Fatal("no spawnable Sigma")
	}
	a.pick(p, sigma.GUID)
	for i := 0; i < 10*62 && (!p.hasBody || p.ownBodyGUID() == 0); i++ {
		a.step()
	}
	if err := a.m.Teleport(p, [3]float64{52, 1, 25}); err != nil {
		t.Fatalf("teleport: %v", err)
	}
	a.run(62)
	soldier := spawnTestBot(t, a, p, "Soldier: 76", gamehost.BotEnemy)
	tm, _ := p.steered()
	if h, half := a.m.aimHeight(p, tm), eyeHeightOf(tm)/2; h <= half {
		t.Fatalf("aim height %.2f m over Sigma's feet, not over half his eye height %.2f m (no volumes posed?)", h, half)
	}
	full := healthNow(a, p)
	if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: gamehost.BotWhich{Entity: uint32(soldier.entity)}, Buttons: 0x01, Ticks: 60}); err != nil {
		t.Fatalf("press: %v", err)
	}
	for range 90 {
		a.step()
	}
	if h := healthNow(a, p); h >= full {
		t.Fatalf("a Soldier bot firing 1 s at Sigma 6 m away never hurt him: %.1f of %.1f", h, full)
	}
}

// Catches: the bot a press or a bot ult takes must be the one the command names: the last spawned, the last of a team, or
// the one with an entity id; a keep press turns the bot to the asked yaw and does not aim it at the player; a bot's
// ultimate is filled like the player's own.
func TestABotTestCommandPicksTheNamedBot(t *testing.T) {
	t.Parallel()
	a, p := botPressBench(t)
	if _, err := a.m.PressWithBot(p, gamehost.BotPress{Buttons: 1, Ticks: 1}); !errors.Is(err, gamehost.ErrNoSuchBot) {
		t.Fatalf("with no bot: %v, want ErrNoSuchBot", err)
	}
	ally := spawnTestBot(t, a, p, "Mercy", gamehost.BotSelf)
	enemy := spawnTestBot(t, a, p, "Reinhardt", gamehost.BotEnemy)
	for _, c := range []struct {
		which gamehost.BotWhich
		want  *Player
	}{
		{gamehost.BotWhich{}, enemy},
		{gamehost.BotWhich{Team: gamehost.WhichEnemy}, enemy},
		{gamehost.BotWhich{Team: gamehost.WhichAlly}, ally},
		{gamehost.BotWhich{Entity: uint32(ally.entity)}, ally},
	} {
		_, got, err := a.m.testBot(p, c.which)
		if err != nil || got != c.want {
			t.Fatalf("which %+v: %v, %v; want %s", c.which, got.Describe(), err, c.want.Describe())
		}
	}
	if _, _, err := a.m.testBot(p, gamehost.BotWhich{Entity: 0xFFFF}); !errors.Is(err, gamehost.ErrNoSuchBot) {
		t.Fatalf("unknown entity: %v", err)
	}
	yaw := 90.0
	if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: gamehost.BotWhich{Team: gamehost.WhichAlly}, Buttons: 0, Ticks: 5, Keep: true, Yaw: &yaw}); err != nil {
		t.Fatalf("keep press: %v", err)
	}
	if ally.bot.yaw != 16384 || ally.bot.press.at != nil {
		t.Fatalf("keep press: yaw %d at %v, want 16384 and no target", ally.bot.yaw, ally.bot.press.at)
	}
	ult, err := a.m.FillBotUltimate(p, gamehost.BotWhich{Team: gamehost.WhichEnemy}, 1)
	if err != nil || ult.Cost <= 0 || ult.Charge != ult.Cost {
		t.Fatalf("bot ult: %+v, %v", ult, err)
	}
}

// Live (2026-11-21, Armor Up!): with four passive Soldier bots only one fired, as a press took the last bot alone, and the
// admin's 1.3 s a call put each next one out of step. Catches: bot "enemies" / "allies" / "all" not pressing and filling every
// bot of that side in one command (ParseBotWhich, pickedBots), or pressing a bot of the other side.
func TestABotPressOfEnemiesPressesEveryEnemyBotAtOnce(t *testing.T) {
	t.Parallel()
	a, p := botPressBench(t)
	ally := spawnTestBot(t, a, p, "Mercy", gamehost.BotSelf)
	first := spawnTestBot(t, a, p, "Reinhardt", gamehost.BotEnemy)
	second := spawnTestBot(t, a, p, "Soldier: 76", gamehost.BotEnemy)
	which, err := gamehost.ParseBotWhich("enemies")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.m.PressWithBot(p, gamehost.BotPress{Which: which, Buttons: 0x01, Ticks: 30}); err != nil {
		t.Fatal(err)
	}
	for _, b := range []*Player{first, second} {
		if b.bot.press.until <= a.m.tick || b.bot.press.buttons != 0x01 {
			t.Errorf("%s holds %#x until %d at tick %d: the enemies press missed it", b.Describe(), b.bot.press.buttons, b.bot.press.until, a.m.tick)
		}
	}
	if ally.bot.press.until > a.m.tick {
		t.Errorf("the ally %s holds the enemies press", ally.Describe())
	}
	if _, err := a.m.FillBotUltimate(p, which, 1); err != nil {
		t.Fatal(err)
	}
	for _, b := range []*Player{first, second} {
		if _, script := b.steered(); ultCharge(script) < script.UltCost() {
			t.Errorf("%s's ultimate %.0f of %.0f: the enemies fill missed it", b.Describe(), ultCharge(script), script.UltCost())
		}
	}
	for text, want := range map[string]gamehost.BotWhich{
		"all":     {All: true},
		"allies":  {Team: gamehost.WhichAlly, All: true},
		"enemy":   {Team: gamehost.WhichEnemy},
		"0x10":    {Entity: 0x10},
		"ENEMIES": {Team: gamehost.WhichEnemy, All: true},
	} {
		if got, err := gamehost.ParseBotWhich(text); err != nil || got != want {
			t.Errorf("ParseBotWhich(%q) = %+v, %v; want %+v", text, got, err, want)
		}
	}
}

// Catches: the bot-hurt test command (az1 heal census) must take every ally bot it picks down to the asked share of its
// pools, as a hit takes them, and leave the bots of the other team as they are.
func TestABotHurtCommandLowersTheAllyBotsPools(t *testing.T) {
	t.Parallel()
	a, p := botPressBench(t)
	first := spawnTestBot(t, a, p, "Mercy", gamehost.BotSelf)
	second := spawnTestBot(t, a, p, "Soldier: 76", gamehost.BotSelf)
	enemy := spawnTestBot(t, a, p, "Reinhardt", gamehost.BotEnemy)
	hurt, err := a.m.HurtBots(p, gamehost.BotWhich{Team: gamehost.WhichAlly}, 0.5)
	if err != nil || len(hurt) != 2 {
		t.Fatalf("hurt allies: %+v, %v; want both", hurt, err)
	}
	for _, b := range []*Player{first, second} {
		v := a.m.combat.Vitals(b.Body())
		if v == nil || math.Abs(v.Total()-v.MostTotal()/2) > 0.01 {
			t.Fatalf("%s pools %v of %v, want half", b.Describe(), v.Now, v.Most)
		}
	}
	if v := a.m.combat.Vitals(enemy.Body()); v == nil || v.Total() != v.MostTotal() {
		t.Fatalf("enemy %s was hurt: %v", enemy.Describe(), v)
	}
	// share 0 kills: a teammate at zero pools still alive is no body Resurrect takes
	if killed, err := a.m.HurtBots(p, gamehost.BotWhich{Entity: uint32(first.entity)}, 0); err != nil || len(killed) != 1 || !a.m.combat.IsDead(first) {
		t.Fatalf("share 0: %+v, %v, dead %v; want the bot dead", killed, err, a.m.combat.IsDead(first))
	}
	if _, err := a.m.HurtBots(p, gamehost.BotWhich{}, 1.5); !errors.Is(err, gamehost.ErrShare) {
		t.Fatalf("share 1.5: %v, want ErrShare", err)
	}
}

// Catches: bot-hurt "me" (the matrix's self-heal and death rows) must lower the account's own hero and leave its bots as they are.
func TestABotHurtCommandOnMeLowersTheOwnHero(t *testing.T) {
	t.Parallel()
	a, p := botPressBench(t)
	enemy := spawnTestBot(t, a, p, "Reinhardt", gamehost.BotEnemy)
	me := p
	if hurt, err := a.m.HurtBots(p, gamehost.BotWhich{Team: gamehost.WhichSelf}, 0.5); err != nil || len(hurt) != 1 {
		t.Fatalf("hurt me: %+v, %v", hurt, err)
	}
	if v := a.m.combat.Vitals(me.Body()); v == nil || math.Abs(v.Total()-v.MostTotal()/2) > 0.01 {
		t.Fatalf("own pools %v, want half", v)
	}
	if v := a.m.combat.Vitals(enemy.Body()); v == nil || v.Total() != v.MostTotal() {
		t.Fatalf("enemy %s was hurt: %v", enemy.Describe(), v)
	}
	if _, err := a.m.HurtBots(p, gamehost.BotWhich{Team: gamehost.WhichSelf}, 0); err != nil || !a.m.combat.IsDead(me) {
		t.Fatalf("share 0: %v, dead %v; want the own hero dead", err, a.m.combat.IsDead(me))
	}
}
