// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
)

// standingEnemyBot is a living standing (not walking, not shooting) enemy Training Bot of team-0 player p's scene.
func standingEnemyBot(t *testing.T, s *scene) *bots.Bot {
	t.Helper()
	for _, b := range s.a.m.bots {
		if b.Team != 0 && !b.Dead && b.Health > 0 && !b.Shooter() && !b.Walking() {
			return b
		}
	}
	t.Fatal("no standing enemy Training Bot")
	return nil
}

// faceBotFrom puts p dist metres from the bot on the side given by (dx, dz) (unit), on a floor at the bot's height, and
// returns the command yaw that faces the bot.
func faceBotFrom(s *scene, p *Player, bot *bots.Bot, dist, dx, dz float64) int {
	start := [3]float64{bot.Position[0] + dx*dist, bot.Position[1], bot.Position[2] + dz*dist}
	p.mover = p.MoverFor(p.bodyGUID(), start, p.mover.Yaw)
	p.mover.Relocate(start)
	return wayYaw(-dx, -dz)
}

// Catches: a projectile that passes a Training Bot without damaging it. Reinhardt's Fire Strike (pierce, explodes and flies
// on through every body) at a standing enemy Training Bot 6 m ahead takes its health (live 2026-10-29: passes through
// enemies, no damage).
func TestFireStrikeDamagesATrainingBotItPassesThrough(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Bots = testDeps(t).Bots },
		sceneHero{"Reinhardt", chargeHero, 0})
	p := s.order[0]
	bot := standingEnemyBot(t, s)
	subject, ok := s.a.m.combat.Resolve(bot.Entity)
	if !ok {
		t.Fatalf("combat knows no bot %08X", bot.Entity)
	}
	yaw := faceBotFrom(s, p, bot, 6, 1, 0)
	s.drive(0.5, actor{p, steady(input{yaw: yaw})})
	before := subject.Vitals.Total()
	s.drive(0.4, actor{p, steady(input{buttons: zBtnE, yaw: yaw})})
	s.drive(1.5, actor{p, steady(input{yaw: yaw})})
	if lost := before - subject.Vitals.Total(); lost <= 0 {
		t.Fatalf("Fire Strike passed the Training Bot without damage (health %.1f -> %.1f)", before, subject.Vitals.Total())
	}
}

// Catches: a hook that pulls a hero body but not a Training Bot. Roadhog's hook at a standing enemy Training Bot 10 m away
// pulls it to max(r + r + 1, 3) m in front of him (live 2026-10-29: pulls the partner, not the training bots).
func TestHookPullsATrainingBot(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 0}, func(d *Deps) { d.Bots = testDeps(t).Bots },
		sceneHero{"Roadhog", tankHero, 0})
	p := s.order[0]
	bot := standingEnemyBot(t, s)
	yaw := faceBotFrom(s, p, bot, 10, 1, 0)
	s.drive(0.5, actor{p, steady(input{yaw: yaw})})
	start := bot.Position
	s.drive(80*0.016, actor{p, steady(input{buttons: btnShift, yaw: yaw})})
	moved := math.Hypot(bot.Position[0]-start[0], bot.Position[2]-start[2])
	along := p.mover.Position[0] - bot.Position[0] // he faces -x
	side := bot.Position[2] - p.mover.Position[2]
	t.Logf("bot moved %.3f m, ends %.3f m in front of the hooker, %.3f m to the side", moved, along, side)
	if moved < 5 {
		t.Fatalf("the Training Bot moved %.3f m: the hook did not pull it", moved)
	}
	if along < 2 || along > 4 || math.Abs(side) > 0.5 {
		t.Fatalf("the Training Bot ends %.3f m in front and %.3f m to the side of the hooker, not about 3 m ahead", along, side)
	}
}

// Catches: a hooked Training Bot held by a curb. Its MoveTo (0x1C9 n0) went by the script's rays (BodyWorld.MoveToward), which
// meet a 0.5 m curb at the knees and end the pull there, 6.5 m out (user report 2026-11-25: "doesnt fully pull ... because of
// terrain"); the bot's body is a mover in the client, whose pull slides its capsule over the curb as a player's (mover/pull.go).
func TestAHookPullsATrainingBotOverACurb(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 0}
	plain := newSceneTuned(t, sizes, func(d *Deps) { d.Bots = testDeps(t).Bots; d.Collision = stageLibrary(t, practice(sizes)) },
		sceneHero{"Roadhog", tankHero, 0})
	at := standingEnemyBot(t, plain).Position
	floor := block{at[0] - 20, at[0] + 20, at[1] - 1, at[1], at[2] - 20, at[2] + 20}    // level with the bot's feet
	curb := block{at[0] + 4, at[0] + 4.4, at[1] - 1, at[1] + 0.5, at[2] - 3, at[2] + 3} // across the pull, 4 m from the bot
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Bots = testDeps(t).Bots; d.Collision = stageLibrary(t, practice(sizes), floor, curb) },
		sceneHero{"Roadhog", tankHero, 0})
	p := s.order[0]
	bot := standingEnemyBot(t, s)
	yaw := faceBotFrom(s, p, bot, 10, 1, 0)
	s.drive(0.5, actor{p, steady(input{yaw: yaw})})
	s.drive(80*0.016, actor{p, steady(input{buttons: btnShift, yaw: yaw})})
	along := p.mover.Position[0] - bot.Position[0] // he faces -x
	t.Logf("the bot ends %.3f m in front of the hooker", along)
	if along < 2 || along > 4 {
		t.Fatalf("the Training Bot ends %.3f m in front of the hooker, not about 3 m: the curb held the pull", along)
	}
}

// Catches: a pull destination in the wrong frame. Roadhog facing +x (yaw 90 degrees off +z) hooks an enemy 10 m on +x: it
// ends in front of him on +x, not off on another axis (live 2026-10-29: pulls to the wrong spot).
func TestHookPullEndsInFrontWhateverWayTheHookerFaces(t *testing.T) {
	t.Parallel()
	for _, way := range [][2]float64{{1, 0}, {-1, 0}, {0.6, -0.8}} {
		sizes := [2]int{1, 1}
		s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
			sceneHero{"Alpha", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
		a, e := s.order[0], s.order[1]
		s.placeFrom(a, a, [3]float64{0, 0, 30})
		s.placeFrom(e, a, [3]float64{way[0] * 10, 0, way[1] * 10})
		yaw := wayYaw(way[0], way[1])
		s.drive(0.3, actor{a, steady(input{yaw: yaw})}, actor{e, steady(input{})})
		s.drive(80*0.016, actor{a, steady(input{buttons: btnShift, yaw: yaw})}, actor{e, steady(input{})})
		hog, end := a.mover.Position, e.mover.Position
		dx, dz := end[0]-hog[0], end[2]-hog[2]
		along := dx*way[0] + dz*way[1]
		side := -dx*way[1] + dz*way[0]
		t.Logf("way %v: victim ends %.3f m along, %.3f m to the side", way, along, side)
		if along < 2 || math.Abs(side) > 0.5 {
			t.Fatalf("way %v: victim ends %.3f m along the aim and %.3f m to the side of the hooker", way, along, side)
		}
	}
}
