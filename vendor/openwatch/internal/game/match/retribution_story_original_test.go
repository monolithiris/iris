// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"openwatch/internal/game/guidname"
	"os"
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
)

// Original-data checks are deliberately opt-in. They inspect/execute the
// server's graph model and never launch the installed game or a game server.
func TestRetributionStoryOriginalBindings(t *testing.T) {
	game := os.Getenv("OPENWATCH_TEST_GAME")
	if game == "" {
		t.Skip("set OPENWATCH_TEST_GAME to inspect the installed mission graphs")
	}
	t.Setenv("OW_CLIENT_EXE", game)
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	a.live(4, p)
	counts := map[int]int{}
	for _, inst := range p.bodyScript.Comp.Instances() {
		if !inst.Stopped {
			counts[inst.Graph.Index]++
		}
	}
	for _, index := range []int{0xF45, 0x125E} {
		if counts[index] != 1 {
			t.Errorf("graph %X runs %d times, want one authored body graph", index, counts[index])
		}
	}
	t.Logf("controller spawn path: %v; stage: %d; F45: %d; 125E: %d", a.m.modePlay.spawnAnswered, a.m.stage(), counts[0xF45], counts[0x125E])
	penalty := p.bodyScript.Comp.Running(downedGraph).FindVar(expr.InstanceScope, 688, false)
	if penalty != nil {
		t.Logf("revive penalty before a down: %v", penalty.Value())
	}
}

func TestRetributionOriginalDifficultyProfiles(t *testing.T) {
	game := os.Getenv("OPENWATCH_TEST_GAME")
	if game == "" {
		t.Skip("set OPENWATCH_TEST_GAME to inspect original AI profiles")
	}
	t.Setenv("OW_CLIENT_EXE", game)
	store := testDeps(t).Graphs
	for _, unit := range []struct {
		body uint64
		want [4]float64
	}{
		{0x0400000000001D40, [4]float64{1.6, 4, 6, 10}},
		{0x0400000000001E7D, [4]float64{40, 100, 150, 200}},
		{0x0400000000001EBB, [4]float64{1.65, 5, 7.5, 10}},
		{0x0400000000001EBD, [4]float64{24.75, 75, 112.5, 150}},
		{0x0400000000002279, [4]float64{1.32, 4, 6, 10}},
	} {
		for level, want := range unit.want {
			profile, err := store.AIDifficultyProfile(unit.body, (archives.Mission{Difficulty: level + 1}).Identifier())
			if err != nil {
				t.Fatal(err)
			}
			if got := profile[0x0D80000000001961]; math.Abs(got-want) > 0.00001 {
				t.Errorf("body %X difficulty %d damage = %.6f, want %.6f", unit.body, level+1, got, want)
			}
			if len(profile) < 31 {
				t.Errorf("body %X difficulty %d has only %d profile values", unit.body, level+1, len(profile))
			}
		}
	}
}

func TestRetributionBreachAtNaturalFloorHeight(t *testing.T) {
	game := os.Getenv("OPENWATCH_TEST_GAME")
	if game == "" {
		t.Skip("set OPENWATCH_TEST_GAME to inspect the original breach interaction")
	}
	t.Setenv("OW_CLIENT_EXE", game)
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	// Position and view for the breach interaction regression.
	p.mover.Relocate([3]float64{-90.325, 1.75, -100.503})
	a.live(2, p)
	if p.bodyScript.Comp.Running(0x144F) == nil {
		t.Fatal("the original prompt did not offer interaction at its natural floor height")
	}
	for i := 0; i < 200 && a.m.objectivePhase(a.m.waves) == archives.PhaseBreach; i++ {
		buttons := 0
		if i%32 < 4 {
			buttons = 4
		}
		at := p.mover.Position
		p.TakeCommands([]commands.Command{{Frame: commandsOf(p) + 1, Buttons: buttons, Yaw: 16108, Pitch: 2842, Subframe: commands.NoSubframe}})
		p.mover.Position = at // the bench has no floor
		a.run(0.016)
	}
	if phase := a.m.objectivePhase(a.m.waves); phase != archives.PhaseArming {
		for _, inst := range a.m.mode.Comp.Instances() {
			if inst.Graph.Index == 0x1424 || inst.Graph.Index == 0x1426 || inst.Graph.Index == 0x105C {
				t.Logf("mode instance %X finished=%v source=%v complete=%v progress=%v", inst.Graph.Index, inst.Finished, inst.Context(nil).Var(expr.InstanceScope, 13628), inst.Context(nil).Var(expr.InstanceScope, 6723), inst.Context(nil).Var(expr.EntityScope, 11057))
				for _, state := range inst.States() {
					if state.Active && (inst.Graph.Index != 0x105C || state.Node.Pos == 1 || state.Node.Pos == 11) {
						t.Logf("  %d %s", state.Node.Pos, state.Node.Class)
					}
				}
			}
		}
		if prompt := p.bodyScript.Comp.Running(0x144F); prompt != nil {
			button := prompt.NodeState(prompt.Graph.Node(1))
			t.Logf("interaction script: sender=%v, logical button active=%v, entity stack=%v, held=%v", prompt.Context(nil).Var(expr.InstanceScope, 40), button != nil && button.Active, p.bodyScript.Comp.EntityVar(33, false), p.bodyScript.Comp.Held)
		}
		for _, prop := range a.m.objects.Runners {
			if prop.Comp == nil {
				continue
			}
			if prompt := prop.Comp.Running(0x144E); prompt != nil {
				t.Logf("device %X: signal=%v activated=%v", prop.Entity(), prompt.Context(nil).Var(expr.InstanceScope, 13841), prompt.Context(nil).Var(expr.EntityScope, 13627))
			}
		}
		t.Fatalf("ordinary interaction stayed in phase %d", phase)
	}
}

func TestRetributionReviveKeepsItsAuthoredPenalty(t *testing.T) {
	game := os.Getenv("OPENWATCH_TEST_GAME")
	if game == "" {
		t.Skip("set OPENWATCH_TEST_GAME to inspect repeated incapacitation")
	}
	t.Setenv("OW_CLIENT_EXE", game)
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	q := a.join(2, "B", 0)
	a.spawn(q)
	a.runToPlay()
	a.live(4, p, q)
	at := p.feet()
	q.mover.Position = [3]float64{at[0] + 1, at[1], at[2]}
	old := p.body
	a.m.combat.Kill(p, nil)
	for elapsed := 0.0; p.body == old && elapsed < 20; elapsed += 0.016 {
		a.live(0.016, p, q)
	}
	if p.body == old {
		t.Fatal("the original graph did not revive the player")
	}
	v := p.bodyScript.Comp.Running(downedGraph).FindVar(expr.InstanceScope, 688, false)
	if v == nil || expr.ToFloat(v.Value(), 0) <= 0 {
		t.Fatalf("revive lost its original repeat-down penalty: new body variable %v", v)
	}
	a.m.combat.Kill(p, nil)
	a.live(0.5, p, q)
	needed := p.bodyScript.Comp.EntityVar(reviveNeeded, false)
	if needed == nil || expr.ToFloat(needed.Value(), 0) <= 3 {
		t.Fatalf("the second down still needs the first down's 3 seconds: %v", needed)
	}
}
