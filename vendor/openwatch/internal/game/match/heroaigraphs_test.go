// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/catalog"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/gamehost"
)

func TestControlFillersUseTheRoundPointWithAuthoredBehaviorGraphs(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeControl, "Control", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios in the map list")
	}
	game.AI = []catalog.AITeam{{Team: 1, Level: 1}}
	a := newBenchWith(t, game, serverOnly(nil))
	human := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(human)
	a.pick(human, strikeHero)
	untilControl(t, a, human)
	a.step()
	point := activePoint(a)
	fillers := botsOf(a.m, 1)
	if point == nil || len(fillers) != 1 || fillers[0].bot.brain == nil {
		t.Fatalf("round point %v, AI team fillers %d", point != nil, len(fillers))
	}
	brain := fillers[0].bot.brain
	component := brain.script.Comp
	if component.Running(0xBA7) == nil || component.Running(0x6D9) != nil {
		t.Fatal("the filler did not start its attack-control roots for the neutral point")
	}
	if v := component.EntityVar(7595, false); v == nil || expr.Int(v.Value()) != 4 {
		t.Fatal("the authored strategy stack did not take the Control goal")
	}
	want := vec3Of(point.Area[0].Centre)
	approaches := false
	for i := 0; i < 62 && !approaches; i++ {
		a.step()
		envelopes, _ := brain.engine.PathGoals()
		for _, envelope := range envelopes {
			if at, ok := envelope.Center.(expr.Vec3); ok && at == want {
				approaches = true
			}
		}
	}
	if !approaches {
		t.Fatal("the controller's authored move did not name the active point's centre")
	}
	bot := fillers[0]
	near := point.Area[0].Centre
	near[1] -= zoneHeight
	outside := false
	for _, offset := range [][2]float64{{9, 0}, {-9, 0}, {0, 9}, {0, -9}} {
		feet := [3]float64{near[0] + offset[0], near[1], near[2] + offset[1]}
		if !inZone(a, point, feet) {
			bot.mover.Relocate(feet)
			outside = true
			break
		}
	}
	if !outside {
		t.Fatal("could not start just outside the active point")
	}
	a.m.base = collision.FlatWorld(near[1], 500)
	insideGoal := false
	for i := 0; i < 62*4 && !inZone(a, point, bot.mover.Position); i++ {
		a.step()
		if goal, known := brain.engine.Destination(); known {
			insideGoal = insideGoal || inZone(a, point, [3]float64{goal.X, goal.Y, goal.Z})
		}
	}
	if !insideGoal || !inZone(a, point, bot.mover.Position) {
		goal, _ := brain.engine.Destination()
		t.Fatalf("the authored capture goal %v led to %v, want both inside the active point", goal, bot.mover.Position)
	}
	at, _, _ := point.Pose()
	for i := 0; i < 62*45 && expr.ToInt(a.m.modeVar(controlOwner), -1) != bot.team; i++ {
		bot.mover.Relocate(at)
		a.step()
	}
	if owner := expr.ToInt(a.m.modeVar(controlOwner), -1); owner != bot.team {
		t.Fatalf("the point owner is %d after the bot stayed on it; want team %d", owner, bot.team)
	}
	a.step()
	if component.Running(0x6D9) == nil || component.Running(0x778) != nil {
		t.Fatalf("after capture: slot %q, defend graph %v, attack graph %v", brain.modeGraphs.slot,
			component.Running(0x6D9) != nil, component.Running(0x778) != nil)
	}
}

func TestSkirmishFillerStartsItsAuthoredWanderMove(t *testing.T) {
	game, ok := testDeps(t).Maps.Find(guidname.MapIlios, guidname.ModeSkirmish, "Skirmish", false, []int{1, 1})
	if !ok {
		t.Skip("no Ilios Skirmish in the map list")
	}
	a := newCustomBench(t, game, Custom{On: true, Owner: 1, AI: []gamehost.AISpec{{
		ID: 0x7A00000000000001, Hero: strikeHero, Team: 1, Difficulty: 1,
	}}})
	human := a.join(1, "blue", 0)
	a.run(2)
	a.spawn(human)
	a.pick(human, strikeHero)
	untilControl(t, a, human)
	for i := 0; i < 62; i++ {
		a.step()
		for _, p := range botsOf(a.m, 1) {
			if br := p.bot.brain; br != nil {
				if wander := br.script.Comp.Running(0xB6F); wander != nil {
					if move := wander.MadeState(wander.Graph.Node(8).State); move != nil && move.Active {
						return
					}
				}
			}
		}
	}
	t.Fatal("the filler did not start Skirmish's authored wander move 0xB6F n8")
}
