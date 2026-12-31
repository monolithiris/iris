// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/gamehost"
)

func TestHeroGraphRulesKeepDefaultsForAbsentLeapAspects(t *testing.T) {
	m := new(Match)
	if got := m.heroGraphRules(nil).Leaps; got != nav.StandInLeaps {
		t.Fatalf("no leap aspects gave %+v, want %+v", got, nav.StandInLeaps)
	}
	var controller, body driver.Aspects
	controller.File(nodes.MovementAspect{Class: nodes.JumpDownClass}, true)
	body.File(nodes.MovementAspect{Class: nodes.JumpDownClass, Height: 1}, true)
	want := nav.Leaps{Up: nav.StandInLeaps.Up}
	if got := m.heroGraphRules(nil, &controller, &body).Leaps; got != want {
		t.Fatalf("explicit controller zero gave %+v, want %+v", got, want)
	}
	body.File(nodes.MovementAspect{Class: nodes.JumpUpClass, Key: [3]int{1}, Height: 0.7}, true)
	want.Up = 0.7
	if got := m.heroGraphRules(nil, &controller, &body).Leaps; got != want {
		t.Fatalf("explicit body jump gave %+v, want %+v", got, want)
	}
}

func TestATestBotReportsItsAuthoredRoute(t *testing.T) {
	s, p, bot := aiTestBot(t)
	br := bot.bot.brain
	names := s.a.m.deps.Names.AI()
	start := bot.mover.Position
	goal := expr.Vec3{X: start[0] + 3, Y: start[1], Z: start[2]}
	var events []int
	br.engine.Request(nodes.AIState{Kind: names.Move, Key: [3]int{900, 1, 1}, Event: func(code int) {
		events = append(events, code)
	}}, true)
	br.engine.Request(nodes.AIState{Kind: names.AtTarget, Key: [3]int{900, 2, 1}, Fields: map[string]expr.Value{
		names.AtTargetPlace: goal,
	}}, true)
	s.drive(0.1, actor{p, steady(input{})})
	if at, ok := br.engine.Destination(); !ok || at != goal {
		t.Fatalf("movement destination = %v, %v, want %v", at, ok, goal)
	}
	if at, ok := br.engine.PathDestination(); !ok || at != goal {
		t.Fatalf("path destination = %v, %v, want %v", at, ok, goal)
	}
	bot.mover.Relocate([3]float64{goal.X - 0.4, goal.Y, goal.Z})
	s.drive(0.1, actor{p, steady(input{})})
	if want := []int{2, 5, 6, 3}; !slices.Equal(events, want) {
		t.Fatalf("route events = %v, want %v", events, want)
	}
	br.script.World.StopPathing()
	if at, ok := br.engine.PathDestination(); ok {
		t.Fatalf("path destination %v remained after StopPathing", at)
	}
	if want := []int{2, 5, 6, 3}; !slices.Equal(events, want) {
		t.Fatalf("StopPathing changed route events to %v, want %v", events, want)
	}
}

func TestHeroBotFollowsWhenItsGraphHasNoDestination(t *testing.T) {
	for _, withHint := range []bool{false, true} {
		name := "no target"
		if withHint {
			name = "no point satisfies both envelopes"
		}
		t.Run(name, func(t *testing.T) {
			a := newBenchWith(t, practice([2]int{1, 0}), func(*Deps) {})
			owner := a.join(1, "blue", 0)
			a.spawn(owner)
			a.pick(owner, guidname.HeroTracer)
			for i := 0; i < 30*62 && !owner.hasBody; i++ {
				a.step()
			}
			if !owner.hasBody {
				t.Fatal("no body of the pick")
			}
			a.run(1)
			info, err := a.m.SpawnBot(owner, guidname.HeroMercy, gamehost.BotOptions{
				Team: gamehost.BotSelf, Follow: true, Place: &gamehost.BotPlace{Ahead: 9},
			})
			if err != nil {
				t.Fatal(err)
			}
			a.step()
			var bot *Player
			for _, candidate := range a.m.heroBots() {
				if candidate.entity == info.Entity {
					bot = candidate
					break
				}
			}
			if bot == nil || bot.bot.brain == nil {
				t.Fatal("follower has no AI controller")
			}
			at := bot.mover.Position
			brain := bot.bot.brain
			names := a.m.deps.Names.AI()
			move := [3]int{900, 1, 1}
			brain.engine.Request(nodes.AIState{Kind: names.Move, Key: move}, true)
			if withHint {
				brain.engine.Request(nodes.AIState{Kind: names.Target, Key: [3]int{900, 2, 1}, Fields: map[string]expr.Value{
					names.TargetPlace: expr.Vec3{X: at[0] + 1, Y: at[1], Z: at[2]},
				}}, true)
				for i, offset := range []float64{1, 20} {
					brain.engine.Request(nodes.AIState{
						Class: "STUStatescriptStatePathGoal_DistanceEnvelope", Key: [3]int{900, 3 + i, 1},
						Fields: map[string]expr.Value{
							"envelopeCenterWS":      expr.Vec3{X: at[0] + offset, Y: at[1], Z: at[2]},
							"envelopeMax":           1.0,
							"rejectOutsideEnvelope": true,
						},
					}, true)
				}
			}
			for i := 0; i < 10*62 && flat(bot.mover.Position, owner.mover.Position) > followArrive+0.5; i++ {
				a.step()
				if in := brain.engine.Intent(); !in.Move || in.MoveKey != move {
					t.Fatal("the unresolved move stopped running")
				}
				if goal, known := brain.engine.Destination(); known {
					t.Fatalf("the graph found a destination %v", goal)
				}
			}
			if d := flat(bot.mover.Position, owner.mover.Position); d > 3.2 {
				t.Fatalf("the follower stopped %.2f m from its owner", d)
			}
		})
	}
}

// Catches: a Mercy who walks by her AI graph turning to her way while she presses Resurrect at a dead teammate, whom she has to face.
func TestABotOnItsGraphsWalkKeepsFacingTheBodyItRevives(t *testing.T) {
	t.Parallel()
	s, p, bot := aiTestBot(t)
	m, br := s.a.m, bot.bot.brain
	names := m.deps.Names.AI()
	at := bot.mover.Position
	br.engine.Request(nodes.AIState{Kind: names.Move, Key: [3]int{900, 1, 1}}, true)
	br.engine.Request(nodes.AIState{Kind: names.AtTarget, Key: [3]int{900, 2, 1}, Fields: map[string]expr.Value{
		names.AtTargetPlace: expr.Vec3{X: at[0] + 3, Y: at[1], Z: at[2]},
	}}, true)
	m.scriptHealth(p.body, -1e6)
	s.drive(0.1, actor{p, steady(input{})})
	if !m.combat.IsDead(p) {
		t.Fatal("the teammate lives")
	}
	br.intent = br.engine.Intent()
	br.target = 0
	mi := m.mindOf(bot)
	const toBody = 12345 // the yaw the press has turned her to
	for _, c := range []struct {
		name  string
		dead  bool // the press began at a dead teammate
		until int
		keeps bool
	}{{"Resurrect", true, 50, true}, {"no press", true, 0, false}, {"a press at someone who died since", false, 50, false}} {
		mi.pressAim, mi.pressDead, mi.pressUntil = p, c.dead, m.tick+c.until
		cmd := commands.Command{Yaw: toBody}
		m.heroGraphMove(bot, br, &cmd, m.tick)
		if cmd.Forward == 0 && cmd.Right == 0 {
			t.Fatalf("%s: she does not walk", c.name)
		}
		if (cmd.Yaw == toBody) != c.keeps {
			t.Errorf("%s: her yaw is %d, want the body's %d kept: %v", c.name, cmd.Yaw, toBody, c.keeps)
		}
	}
}
