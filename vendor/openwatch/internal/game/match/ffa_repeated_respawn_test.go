// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/gamehost"
)

func TestCustomFreeForAllRoomAIRespawnsAfterRepeatedKills(t *testing.T) {
	for _, tc := range []struct {
		name  string
		limit uint32
	}{{"active match", 20}, {"score limit", 1}} {
		t.Run(tc.name, func(t *testing.T) {
			game, ok := testDeps(t).Maps.Find(guidname.MapDorado, deathmatchMode, "", true, []int{2})
			if !ok {
				t.Fatal("Dorado Deathmatch is missing from the installed game data")
			}
			a := newCustomBench(t, game, Custom{On: true, ModeRules: []gamehost.HeroSetting{
				{ID: 0x25C8, Kind: gamehost.SettingEnum, Bits: startManual},
				{ID: dmLimitRule, Kind: gamehost.SettingInt, Bits: tc.limit},
			}, AI: []gamehost.AISpec{{ID: 1, Hero: guidname.HeroSoldier76, Team: 1, Difficulty: 1}}})
			a.m.StartGameMode()
			killer := a.join(1, "A", 0)
			view := viewOf(t, a, killer)
			a.ackDelay(killer, 4, nil)
			a.spawn(killer)
			a.pick(killer, strikeHero)
			var victim *Player
			for end := a.now + 90; a.now < end && modeStage(a) < stageRound; {
				a.step()
				if victim == nil {
					if bots := a.m.heroBots(); len(bots) == 1 {
						victim = bots[0]
						victim.bot.passive = true // isolate the controlled kills
					}
				}
			}
			a.run(3)
			if modeStage(a) != stageRound || !killer.hasBody || victim == nil || !victim.hasBody || victim.controller == nil {
				t.Fatalf("stage=%d player body=%t, want active Deathmatch with one room bot", modeStage(a), killer.hasBody)
			}
			controller := victim.controller
			for kill := 1; kill <= 3; kill++ {
				old := victim.body
				if a.m.combat.IsDead(victim) || !victim.RespawnFromGraph() || !view.Exists(old) {
					t.Fatalf("before kill %d, bot %08X dead=%t graph respawn=%t visible=%t", kill, old, a.m.combat.IsDead(victim), victim.RespawnFromGraph(), view.Exists(old))
				}
				var orders, activeOrders int
				respawn := controller.World.Respawn
				controller.World.Respawn = func(r nodes.RespawnRequest) {
					orders++
					if modeStage(a) == stageRound {
						activeOrders++
					}
					respawn(r)
				}
				a.m.combat.Kill(victim, killer)
				for end := a.now + 16; a.now < end && victim.body == old && modeStage(a) == stageRound; {
					a.step()
				}
				if got := dmScore(killer); got != kill {
					t.Fatalf("kill %d: fighter score %d, want %d", kill, got, kill)
				}
				if uint32(kill) == tc.limit {
					a.run(16)
					if modeStage(a) < stageRoundEnd || activeOrders != 0 {
						t.Fatalf("score limit: stage=%d, in-play respawn orders=%d, want results without an in-play respawn", modeStage(a), activeOrders)
					}
					t.Logf("score limit: stage=%d, results respawn orders=%d", modeStage(a), orders-activeOrders)
					return
				}
				controller.World.Respawn = respawn
				if modeStage(a) != stageRound || victim.body == old || a.m.combat.IsDead(victim) || victim.controller != controller || orders != 1 {
					t.Fatalf("kill %d: bot %08X -> %08X dead=%t stage=%d controller retained=%t, respawn orders=%d", kill, old, victim.body, a.m.combat.IsDead(victim), modeStage(a), victim.controller == controller, orders)
				}
				a.run(1)
				health, _, known := view.Health(victim.body)
				if view.Exists(old) || !known || health <= 0 {
					t.Fatalf("kill %d: observer kept old body %08X=%t, new body %08X health=%g known=%t", kill, old, view.Exists(old), victim.body, health, known)
				}
				t.Logf("kill %d: body %08X -> %08X, observer health %g", kill, old, victim.body, health)
			}
		})
	}
}
