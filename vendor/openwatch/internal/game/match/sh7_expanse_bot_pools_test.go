// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Catches: in Workshop Expanse (Skirmish) a test command's hero bot had no health record a second after it was put in
// (combat.Vitals(bot.body) nil), so its hero AI read its pawn's pool 0 as 0 (B15 n13 STUConfigVarGetEntityHealth <= 0), took the dead
// branch and never engaged. Asserts: the bot's body holds its hero's pools (Soldier: 76's 200 health) and the bot hurts the player within 15 s, in Workshop Expanse as in the Practice Range.
func TestABotInWorkshopExpanseHasItsHerosPools(t *testing.T) {
	t.Parallel()
	const soldier uint64 = guidname.HeroSoldier76
	expanse, ok := testDeps(t).Maps.Find(guidname.MapWorkshopExpanse, guidname.ModeSkirmish, "", false, []int{1, 1})
	if !ok {
		t.Skip("no Workshop Expanse Skirmish in the map list")
	}
	for _, g := range []struct {
		name string
		game catalog.GameMap
	}{{"Workshop Expanse", expanse}, {"Practice Range", practice([2]int{1, 0})}} {
		a := newBenchWith(t, g.game, func(*Deps) {})
		p := a.join(1, "blue", 0)
		a.spawn(p)
		a.pick(p, guidname.HeroTracer)
		for i := 0; i < 30*62 && !p.hasBody; i++ {
			a.step()
		}
		a.run(1)
		leaveServedRoom(t, a, p)
		info, err := a.m.SpawnBot(p, soldier, gamehost.BotOptions{Team: gamehost.BotEnemy})
		if err != nil {
			t.Fatalf("%s: spawn bot: %v", g.name, err)
		}
		var bot *Player
		for _, b := range a.m.heroBots() {
			if b.entity == info.Entity {
				bot = b
			}
		}
		full, hurt := healthNow(a, p), -1
		for i := 0; i < 15*62 && hurt < 0; i++ {
			a.step()
			if healthNow(a, p) < full || a.m.combat.IsDead(p) {
				hurt = i
			}
		}
		if v := a.m.combat.Vitals(bot.body); v == nil || v.Most[0] != 200 {
			t.Fatalf("%s: the bot's body %08X holds %+v, want Soldier: 76's 200 health", g.name, bot.body, v)
		}
		if hurt < 0 {
			t.Fatalf("%s: the bot never hurt the player in 15 s (engaged %v)", g.name, bot.bot.brain != nil && bot.bot.brain.target != 0)
		}
		t.Logf("%s: the bot hurt the player %.1f s later", g.name, float64(hurt)/62)
	}
}
