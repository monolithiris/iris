// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/heroselect"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/game/world"
)

func TestBountyHunterReplicatesTheTargetAndScoresThePresetBonuses(t *testing.T) {
	t.Parallel()
	const (
		mode        = 0x0230000000000070
		card        = 0x06300000000001A3
		bountiesVar = 12803
		rankedVar   = 11306
		markerGraph = 0x2FBF
	)
	a, players := ffaBench(t, mode, card, 4, func(d *Deps) {
		d.Settings.Rules = map[int]expr.Value{dmLimitRule: 650}
	})
	first, hunter, victim, firstVictim := players[0], players[1], players[2], players[3]
	view := viewOf(t, a, hunter)
	a.ackDelay(hunter, 4, nil)
	a.run(1)
	kill := func(killer, killed *Player, points int) {
		t.Helper()
		for sec := 0; sec < 30 && (!killed.hasBody || a.m.combat.IsDead(killed) || a.m.combat.Invincible(killed.body)); sec++ {
			a.run(1)
		}
		if !a.m.combat.Kill(killed, killer) {
			t.Fatalf("%s could not kill %s (body %v, dead %v, invincible %v)", killer.name, killed.name, killed.hasBody,
				a.m.combat.IsDead(killed), a.m.combat.Invincible(killed.body))
		}
		a.run(1)
		if score := dmScore(killer); score != points {
			t.Fatalf("%s's score is %d, want %d", killer.name, score, points)
		}
	}
	checkTarget := func(p *Player) {
		t.Helper()
		targets, _ := view.Var(GameModeEntity, 0, bountiesVar).(expr.Array)
		if len(targets) != 1 || expr.ToEntity(targets[0]) != p.entity {
			t.Fatalf("client bounty targets %v, want only %s (%08X)", targets, p.name, p.entity)
		}
		if view.Instance(p.body, markerGraph) == 0 {
			t.Fatalf("client received no marker graph for %s's body", p.name)
		}
	}
	// 0xF74 awards claim points for the first bounty and for taking it from a holder.
	kill(first, firstVictim, 300)
	checkTarget(first)
	kill(hunter, victim, 100)
	checkTarget(first)
	kill(hunter, first, 400)
	checkTarget(hunter)
	kill(hunter, victim, 700)
	if stage := modeStage(a); stage <= stageRound {
		t.Fatalf("stage %d after the bounty holder reached 700 points, want the end", stage)
	}
	ranked, _ := view.Var(GameModeEntity, 0, rankedVar).(expr.Array)
	if len(ranked) != len(players) || expr.ToEntity(ranked[0]) != hunter.entity || expr.ToEntity(ranked[1]) != first.entity {
		t.Fatalf("client ranked list %v, want %d players led by %s, then %s", ranked, len(players), hunter.name, first.name)
	}
}

func TestBountyHunterKeepsHeroSelectClosedDuringPlayOfTheGame(t *testing.T) {
	t.Parallel()
	const mode, card = 0x0230000000000070, 0x06300000000001A3
	a, players := ffaBench(t, mode, card, 2, func(d *Deps) {
		d.Settings.Rules = map[int]expr.Value{dmLimitRule: 300}
	})
	winner, victim := players[0], players[1]
	view := viewOf(t, a, winner)
	for _, p := range players {
		a.ackDelay(p, 4, nil)
	}
	start := len(a.boxes[winner].entities)
	if !a.m.combat.Kill(victim, winner) {
		t.Fatal("could not score the final elimination")
	}
	for until := a.now + 16; a.now < until; {
		a.run(0.25)
		if !winner.hasBody && view.Instance(GameModeEntity, 0x282) != 0 {
			break
		}
	}
	if winner.hasBody || view.Instance(GameModeEntity, 0x282) == 0 || a.m.Finished() {
		t.Fatal("did not reach the authored Play of the Game step with the winner's pawn gone")
	}
	box := a.boxes[winner]
	for _, u := range box.entities[start:] {
		if u.Entity != winner.entity || u.Op != world.OpUpdate || u.Build == nil {
			continue
		}
		fields, err := servertest.ReadUpdate(box.records[u])
		if err != nil {
			t.Fatal(err)
		}
		if allowed, ok := fields.Uint(74, 6); ok && allowed != 0 {
			t.Errorf("the match ending sent hero-select permission %d", allowed)
		}
	}
	if got := view.Var(winner.entity, 0, heroselect.OpenSelect); expr.Truthy(got) {
		t.Errorf("the client's hero-select flag is %v during Play of the Game", got)
	}
}
