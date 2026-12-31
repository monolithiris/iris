// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
)

func TestMysteryDuelWaitsForBothTeamsAndScoresRounds(t *testing.T) {
	const (
		blackForestWinter = 0x08000000000007F7
		mysteryDuelPreset = 0x0FD0000000000021
		mysteryDuelCard   = 0x063000000000001D
	)
	for _, tc := range []struct {
		name          string
		seats, rounds int
		queued        bool
	}{
		{name: "custom", seats: 1, rounds: 5},
		{name: "queue", seats: 1, rounds: 1, queued: true},
		{name: "two per team", seats: 2, rounds: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps := testDeps(t)
			game, ok := deps.Maps.Find(blackForestWinter, guidname.ModeElimination, "Mystery Duel", false, []int{tc.seats, tc.seats})
			if !ok {
				t.Fatal("Black Forest (Winter) has no Elimination fixture")
			}
			var a *bench
			if tc.queued {
				a = newBenchCard(t, game, mysteryDuelCard, nil)
			} else {
				game.PremadeRuleset = mysteryDuelPreset
				a = newCustomBench(t, game, Custom{On: true, Owner: 1})
			}
			preset, ok := deps.Graphs.Premade().ByGUID(mysteryDuelPreset, guidname.ModeElimination)
			if !ok {
				t.Fatal("no Mystery Duel ruleset")
			}
			teamRule := preset.TeamRules[0]
			pool := graph.HeroList{Class: teamRule.HeroClass, Heroes: teamRule.Heroes}
			var teams [2][]*Player
			for team := range teams {
				for slot := range tc.seats {
					account := uint64(team*tc.seats + slot + 1)
					p := a.join(account, string(rune('A'+account-1)), team)
					teams[team] = append(teams[team], p)
					if wire := a.m.participant(p)[2]; wire != slot {
						t.Fatalf("team %d participant slot %v, want %d", team, wire, slot)
					}
				}
			}
			for _, p := range teams[0] {
				a.spawn(p)
			}
			a.run(10)
			if !a.m.modePlay.mode.Waiting() {
				t.Fatalf("duel started before team 1 finished loading (stage %d)", modeStage(a))
			}
			for _, p := range teams[1] {
				a.spawn(p)
			}
			for round := 1; round <= tc.rounds; round++ {
				for i := 0; i < 62*25 && modeStage(a) != stageRound && !a.m.over(); i++ {
					a.step()
				}
				if modeStage(a) != stageRound || a.m.over() {
					t.Fatalf("round %d did not start (stage %d, over %t)", round, modeStage(a), a.m.over())
				}
				for slot, aPlayer := range teams[0] {
					bPlayer := teams[1][slot]
					if !aPlayer.hasBody || !bPlayer.hasBody || a.m.combat.IsDead(aPlayer) || a.m.combat.IsDead(bPlayer) {
						t.Fatalf("round %d slot %d did not spawn both opponents alive", round, slot)
					}
					if aPlayer.hero.GUID != bPlayer.hero.GUID || !pool.Allows(aPlayer.hero.GUID) {
						t.Fatalf("round %d slot %d assigned heroes %#x and %#x; want the same allowed hero", round, slot, aPlayer.hero.GUID, bPlayer.hero.GUID)
					}
				}
				for slot, loser := range teams[1] {
					a.m.combat.Kill(loser, teams[0][slot])
				}
				for i := 0; i < 62*8 && modeStage(a) == stageRound && !a.m.over(); i++ {
					a.step()
				}
				if modeStage(a) == stageRound && !a.m.over() {
					t.Fatalf("round %d continued after team 1 was eliminated", round)
				}
			}
			if tc.rounds < 5 {
				return
			}
			for i := 0; i < 62*9 && !a.m.over(); i++ {
				a.step()
			}
			if got, known := a.m.wonBy(); !a.m.over() || !known || got != 0 {
				t.Fatalf("after five round wins: over %t, winner %d (known %t); want team 0", a.m.over(), got, known)
			}
		})
	}
}
