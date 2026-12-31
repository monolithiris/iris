// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/clientview"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

func TestFFAUpperHUDReceivesTheOtherPlayersScore(t *testing.T) {
	t.Parallel()
	for _, snowball := range []bool{false, true} {
		name := "Deathmatch"
		if snowball {
			name = "Snowball Deathmatch"
		}
		t.Run(name, func(t *testing.T) {
			var a *bench
			var players []*Player
			if !snowball {
				a, players = deathmatchBench(t, 2, nil)
			} else {
				game, ok := testDeps(t).Maps.Find(0x080000000000070D, snowballDeathmatchMode, "", true, []int{8})
				if !ok {
					t.Fatal("no Snowball Deathmatch on Ecopoint")
				}
				a = newBenchCard(t, game, 0x0630000000000107, nil)
				players = []*Player{a.join(1, "Alpha", 0), a.join(2, "Bravo", 0)}
				for _, p := range players {
					a.spawn(p)
				}
				for sec := 0; sec < 55 && modeStage(a) < stageRound; sec++ {
					a.run(1)
				}
				if modeStage(a) != stageRound || players[1].hero.GUID != guidname.HeroMei {
					t.Fatalf("Snowball Deathmatch did not start (stage %d, hero %X)", modeStage(a), players[1].hero.GUID)
				}
			}

			views := []*clientview.Client{viewOf(t, a, players[0]), viewOf(t, a, players[1])}
			for _, p := range players {
				a.ackDelay(p, 4, nil)
			}
			a.run(1)
			loser, leader := players[0], players[1]
			for wants := 1; wants <= 2; wants++ {
				for sec := 0; sec < 30 && (!loser.hasBody || a.m.combat.IsDead(loser) || a.m.combat.Invincible(loser.body)); sec++ {
					a.run(1)
				}
				if !a.m.combat.Kill(loser, leader) {
					t.Fatalf("%s could not kill %s", leader.name, loser.name)
				}
				a.run(1)
				if got := dmScore(leader); got != wants {
					t.Fatalf("server score %d, want %d", got, wants)
				}
				for i, view := range views {
					rank, _ := view.Var(GameModeEntity, 0, 11306).(expr.Array)
					if len(rank) == 0 || expr.ToEntity(rank[0]) != leader.entity {
						t.Fatalf("%s's HUD reads the wrong leader from %v", players[i].name, rank)
					}
					if got := view.Var(leader.entity, 0, dmScoreVar); expr.Int(got) != wants {
						t.Errorf("%s's upper HUD reads %v for %s, want %d", players[i].name, got, leader.name, wants)
					}
					if hero, _ := view.Var(leader.entity, 0, ffaHUDHeroVar).(expr.Asset); hero.GUID != leader.hero.GUID {
						t.Errorf("%s's upper HUD reads hero %X for %s, want %X", players[i].name, hero.GUID, leader.name, leader.hero.GUID)
					}
				}
			}
		})
	}
}
