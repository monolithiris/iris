// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/archives"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/rulesets"
)

func TestRetributionExtractionWaitsForTheAuthoredObjective(t *testing.T) {
	a, p := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.runToPlay()
	a.live(2, p)

	objective := a.m.mode.Comp.Running(archives.ObjectiveGraph)
	if objective == nil || !a.m.waves.begun || !p.hasBody || a.m.over() {
		t.Fatal("the test needs a live mission with its objective running")
	}
	a.m.mode.Comp.Destroy(objective)
	p.mover.Relocate(archives.Extraction)
	a.m.stepWaves()
	if a.m.over() {
		t.Fatal("distance to the dropship ended the match while the authored objective was unavailable")
	}
}

func TestStormRisingUsesTheSharedTrackerForAuthoredFlowProgress(t *testing.T) {
	a, p := stormRisingStory(t)
	inst := a.m.mode.Comp.Running(0x197B)
	if inst == nil || !a.m.earlier() {
		t.Fatal("the test needs Storm Rising's mode graph")
	}
	var tracker int = -1
	for _, n := range inst.Graph.Nodes {
		if n.Pos == 66 && n.UID == 285 && n.Class == "STUStatescriptStateTrackFlowProgress" {
			tracker = n.State
			break
		}
	}
	if tracker < 0 {
		t.Fatal("0x197B n66 is not the flow progress tracker")
	}
	const (
		players = 8892
		goal    = 7595
		flow    = 8742
	)
	write := func(id int, v expr.Value) { inst.Write(expr.VarRef{Scope: expr.EntityScope, ID: id}, true, v) }
	at := p.feet()
	write(players, expr.Array{expr.Vec3{X: at[0], Y: at[1], Z: at[2]}})
	write(goal, expr.Vec3{X: at[0] + 30, Y: at[1], Z: at[2]})
	write(flow, expr.F32(-99))
	if s := inst.State(tracker); !s.Active {
		s.Begin(0)
	}
	a.run(0.1)
	if got := expr.Float(inst.FindVar(expr.EntityScope, flow, false).Value()); got < 0 {
		t.Fatalf("the authored flow output stayed at %.1f", got)
	}
}

func TestRetributionStoryPicksUseTheAuthoredRulesetTeam(t *testing.T) {
	a, _ := retributionBench(t, guidname.CardRetributionStoryNormal)
	a.m.teamRules = map[int]rulesets.TeamRule{0: {
		HeroClass: "STUGameModeAvailableHeroesSpecific",
		Heroes:    []uint64{guidname.HeroAna},
	}}
	if !a.m.heroAllowed(0, guidname.HeroAna) || a.m.heroAllowed(0, guidname.HeroMoira) {
		t.Fatal("the story pick ignored its ruleset team's authored hero restriction")
	}
	if !a.m.heroAllowed(1, guidname.HeroSoldier76) {
		t.Fatal("the story roster restricted the enemy team")
	}
}
