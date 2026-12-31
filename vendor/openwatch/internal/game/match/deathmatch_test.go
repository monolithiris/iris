// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// deathmatchMode is the Deathmatch game mode (0C5), played here on the map 0x5B.
const deathmatchMode = guidname.ModeDeathmatch

// The Deathmatch variables the tests read: a player's score on its controller (0x9C3), the mode entity's leader (0x2C29) and the
// score limit of the ruleset (0x2295).
const (
	dmScoreVar  = 2499
	dmLeaderVar = 11305
	dmLimitRule = 0x2295
)

// deathmatchBench is a Deathmatch match of n players on one hero, run into its match stage.
func deathmatchBench(t *testing.T, n int, tune func(*Deps)) (*bench, []*Player) {
	t.Helper()
	return ffaBench(t, deathmatchMode, 7, n, tune)
}

// ffaBench is a free-for-all match of mode on Temple of Anubis under the queue card, n players on one hero, run into its match
// stage.
func ffaBench(t *testing.T, mode, card uint64, n int, tune func(*Deps)) (*bench, []*Player) {
	t.Helper()
	game, ok := testDeps(t).Maps.Find(guidname.MapTempleOfAnubis, mode, "", true, []int{n})
	if !ok {
		t.Skip("no data for the map")
	}
	a := newBenchCard(t, game, card, tune)
	if a.m.modePlay.mode == nil {
		t.Fatal("no mode script")
	}
	var ps []*Player
	for i := 0; i < n; i++ {
		p := a.join(uint64(i+1), string(rune('A'+i)), 0)
		a.spawn(p)
		a.pick(p, strikeHero)
		ps = append(ps, p)
	}
	for sec := 0; sec < 90 && modeStage(a) < stageRound; sec++ {
		a.run(1)
	}
	a.run(3)
	if got := modeStage(a); got != stageRound {
		t.Fatalf("stage %d, want the match (%d)", got, stageRound)
	}
	for _, p := range ps {
		if !p.hasBody || p.controller == nil {
			t.Fatalf("%s has no hero or no controller in the match (body %v)", p.name, p.hasBody)
		}
	}
	return a, ps
}

// dmScore is a player's Deathmatch score, the variable 0x9C3 of its controller.
func dmScore(p *Player) int {
	if v := p.controller.Comp.EntityVar(dmScoreVar, false); v != nil {
		return expr.Int(v.Value())
	}
	return 0
}

// A kill in Deathmatch is a point for the killer's controller (0x9C3 on its entity): the engine's elimination message reaches the
// killer's controller as well as its body, the controller's entity filter knows the eliminated body is a hero, and the mode's
// answer goes to the controller of the killer's body. After commit f6a9bd90 (rounds_test.go
// TestDeathmatchKillsScoreOnTheKillersController).
func TestDeathmatchKillsScoreOnTheKillersController(t *testing.T) {
	t.Parallel()
	a, ps := deathmatchBench(t, 2, nil)
	a.m.combat.Kill(ps[1], ps[0])
	a.run(2)
	if got := dmScore(ps[0]); got != 1 {
		t.Errorf("the killer's score is %d, want 1", got)
	}
	if got := dmScore(ps[1]); got != 0 {
		t.Errorf("the victim's score is %d, want 0", got)
	}
}

// Deathmatch ends when the player in front reaches the score limit (the ruleset's 0x2295): the mode's ranked list of the players
// is the graphs' own, the leader watch reads its first entry, and the stage after the match is 4. The limit is a custom game's
// value here (3), which every script of the match reads through its rulesets. After commit f6a9bd90
// (rounds_test.go TestDeathmatchEndsWhenTheLeaderReachesTheScoreLimit).
func TestDeathmatchEndsWhenTheLeaderReachesTheScoreLimit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		slot int
	}{{"initial leader", 0}, {"new leader", 2}} {
		t.Run(tc.name, func(t *testing.T) {
			a, ps := deathmatchBench(t, 4, func(d *Deps) {
				d.Settings.Rules = map[int]expr.Value{dmLimitRule: 3}
			})
			leader := ps[tc.slot]
			for _, victim := range ps {
				if victim == leader {
					continue
				}
				a.m.combat.Kill(victim, leader)
				a.run(1)
				if modeStage(a) == stageRound {
					got := a.m.modePlay.mode.Comp.EntityVar(dmLeaderVar, false)
					if got == nil || expr.ToEntity(got.Value()) != leader.entity {
						t.Errorf("the leader after %d kills is %v, want %v", dmScore(leader), got, leader.entity)
					}
				}
			}
			a.run(3)
			if got := modeStage(a); got <= stageRound {
				t.Errorf("stage %d after the leader's third kill with a limit of 3 (score %d), want the end (%d)", got, dmScore(leader), stageRoundEnd)
			}
		})
	}
}
