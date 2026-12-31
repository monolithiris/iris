// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

const stageRound = 3

// firstAlive is the first living player of a team.
func firstAlive(a *bench, ps []*Player, team int) *Player {
	for _, p := range ps {
		if p.team == team && p.hasBody && !a.m.combat.IsDead(p) {
			return p
		}
	}
	return nil
}

// modeStage is the stage the mode's graph is in (-1: none).
func modeStage(a *bench) int {
	if a.m.modePlay.mode == nil {
		return -1
	}
	stage, ok := a.m.modePlay.mode.Stage()
	if !ok {
		return -1
	}
	return stage
}

// Each player's 0xD70 instance on the mode entity sends one hero per round (n8), even for a lost round.
func TestLimitedDuelSendsBothHeroHistories(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapEcopointAntarctica, guidname.ModeElimination, "Limited Duel", false, []int{1, 1})
	if !ok {
		t.Fatal("no Limited Duel on Ecopoint")
	}
	game.PremadeRuleset = 0x0FD0000000000068
	a := newCustomBench(t, game, Custom{On: true, Owner: 1})
	players := [2]*Player{a.join(1, "A", 0), a.join(2, "B", 1)}
	view := viewOf(t, a, players[0])
	for _, p := range players {
		a.ackDelay(p, pingTrip, nil)
		a.spawn(p)
	}
	facts := controllerFacts{a.m}
	var played [2]expr.Array
	for round, winner := range []int{0, 1, 0, 0, 1, 0, 0} {
		for i := 0; i < 62*20; i++ {
			a.step()
			if modeStage(a) == 1 && screenInstance(players[0]) != 0 && len(facts.UsableHeroes(players[0].entity)) == 3 {
				break
			}
		}
		choices := facts.UsableHeroes(players[0].entity)
		if len(choices) != 3 || !slices.Equal(choices, facts.UsableHeroes(players[1].entity)) {
			t.Fatalf("round %d did not offer both players the same three heroes", round+1)
		}
		for team, p := range players {
			a.pick(p, choices[team])
		}
		for i := 0; i < 62*30 && modeStage(a) != stageRound; i++ {
			a.skipIdle(players[0], 1)
			a.step()
		}
		for team, p := range players {
			if modeStage(a) != stageRound || !p.hasBody || !slices.Contains(choices, p.hero.GUID) {
				t.Fatalf("round %d team %d did not spawn with one of %x", round+1, team, choices)
			}
			played[team] = append(played[team], expr.Asset{GUID: p.hero.GUID})
		}
		a.m.combat.Kill(players[1-winner], players[winner])
		for i := 0; i < 62*8 && modeStage(a) == stageRound; i++ {
			a.step()
		}
	}
	a.run(1)
	body := view.Entity(GameModeEntity).Body
	var seen [2]bool
	for inst, graph := range body.Instances {
		if graph != 0xD70 {
			continue
		}
		team := expr.ToInt(body.Vars[[2]int{inst, 9044}], -1)
		if team < 0 || team >= len(players) || seen[team] {
			t.Fatalf("unexpected result row for team %d", team)
		}
		seen[team] = true
		got, _ := body.Vars[[2]int{inst, 9041}].(expr.Array)
		if !slices.Equal(got, played[team]) {
			t.Errorf("team %d result heroes %v, want %v", team, got, played[team])
		}
	}
	if !seen[0] || !seen[1] {
		t.Fatalf("missing result row: teams seen %v", seen)
	}
}

func TestLockoutEliminationBlocksTheWinningTeamsHero(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapEcopointAntarctica, guidname.ModeElimination, "Lockout Elimination", false, []int{1, 1})
	if !ok {
		t.Fatal("no Elimination on Ecopoint")
	}
	game.PremadeRuleset = 0x0FD0000000000067
	a := newCustomBench(t, game, Custom{On: true, Owner: 1})
	winner, loser := a.join(1, "A", 0), a.join(2, "B", 1)
	for _, p := range []*Player{winner, loser} {
		a.spawn(p)
		a.pick(p, strikeHero)
	}
	for i := 0; i < 62*30 && modeStage(a) != stageRound; i++ {
		a.step()
	}
	if modeStage(a) != stageRound || winner.hero.GUID != strikeHero || loser.hero.GUID != strikeHero {
		t.Fatal("the two players did not start with the same hero")
	}
	a.m.combat.Kill(loser, winner)
	for i := 0; i < 62*20 && modeStage(a) != 1; i++ {
		a.step()
	}
	facts := controllerFacts{a.m}
	if modeStage(a) != 1 || facts.CanUse(winner.entity, strikeHero) || !facts.CanUse(loser.entity, strikeHero) {
		t.Fatal("the next round should block the hero only for the winning team")
	}
}

// An Elimination round ends when a team has no living hero left: the mode graph keeps one list of living bodies for each team
// (its TrackTargets states filter the bodies by the team flags in their masks) and compares them with how many players each team
// has (STUConfigVarGetNumPlayersOnTeam). Before the filter's masks and the team's player count were answered, both lists held everyone and the round
// could not end by the kills. After commit 3e2fe804 (rounds_test.go
// TestAnEliminationRoundEndsWhenATeamIsWiped), on Ecopoint: Antarctica with one hero for all four players.
func TestAnEliminationRoundEndsWhenATeamIsWiped(t *testing.T) {
	t.Parallel()
	const eliminationMode, ecopointMap = guidname.ModeElimination, guidname.MapEcopointAntarctica
	game, ok := testDeps(t).Maps.Find(ecopointMap, eliminationMode, "", false, []int{3, 3})
	if !ok {
		t.Skip("no Elimination data")
	}
	a := newBenchWith(t, game, nil)
	if a.m.modePlay.mode == nil {
		t.Fatal("no mode script")
	}
	var ps []*Player
	for i := 0; i < 4; i++ {
		p := a.join(uint64(i+1), string(rune('A'+i)), i%2)
		a.spawn(p)
		a.pick(p, strikeHero)
		ps = append(ps, p)
	}
	for sec := 0; sec < 90 && modeStage(a) < stageRound; sec++ {
		a.run(1)
	}
	if got := modeStage(a); got != stageRound {
		t.Fatalf("stage %d after 90 s, want the round (%d)", got, stageRound)
	}
	a.run(1)
	if got := modeStage(a); got != stageRound {
		t.Fatalf("the round ended with nobody dead (stage %d)", got)
	}
	killer := firstAlive(a, ps, 1)
	if killer == nil || firstAlive(a, ps, 0) == nil {
		t.Fatal("a team has no living hero at the round's start")
	}
	a.m.combat.Kill(firstAlive(a, ps, 0), killer)
	a.run(3)
	if got := modeStage(a); got != stageRound {
		t.Fatalf("the round ended with one of two heroes of a team dead (stage %d)", got)
	}
	a.m.combat.Kill(firstAlive(a, ps, 0), killer)
	for sec := 0; sec < 10 && modeStage(a) == stageRound; sec++ {
		a.run(1)
	}
	if got := modeStage(a); got != stageRoundEnd && got != 1 {
		t.Errorf("stage %d ten seconds after a team was wiped, want the round over (%d) or the next round's (1)", got, stageRoundEnd)
	}
}
