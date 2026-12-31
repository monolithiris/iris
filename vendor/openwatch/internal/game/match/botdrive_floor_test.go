// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
)

func TestABotFollowsItsRouteWhenItsGoalIsOnAnotherFloor(t *testing.T) {
	sizes := [2]int{2, 0}
	deck := block{-2, 2, 5.75, 6, -2, 2}
	library := stageLibrary(t, practice(sizes), deck)
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = library },
		sceneHero{"Owner", guidname.HeroTracer, 0}, sceneHero{"Follower", guidname.HeroMercy, 0})
	m := s.a.m
	owner, follower := s.order[0], s.order[1]
	above := [3]float64{0, 6, 0}
	below := [3]float64{0, 1, 0}
	owner.mover.Relocate(above)
	follower.mover.Relocate(below)
	follower.bot = &heroBot{follow: true, owner: owner, drive: &botDrive{
		goal: above, planned: m.tick, bestTick: m.tick, anchor: below, anchorTick: m.tick,
		way: [][3]float64{{4, 1, 0}, {4, 6, 0}, above},
	}}
	var cmd commands.Command
	m.drive(follower, &cmd, m.tick)
	if cmd.Forward <= 0 || cmd.Yaw != wayYaw(4, 0) || follower.bot.drive.paused {
		t.Fatalf("the follower stopped under its owner instead of taking the route: forward %d, yaw %d", cmd.Forward, cmd.Yaw)
	}
}

func TestABotCanReachTheFloorBelowAnAirborneGoal(t *testing.T) {
	sizes := [2]int{2, 0}
	library := stageLibrary(t, practice(sizes))
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = library },
		sceneHero{"Owner", guidname.HeroTracer, 0}, sceneHero{"Follower", guidname.HeroMercy, 0})
	m := s.a.m
	owner, follower := s.order[0], s.order[1]
	owner.mover.Relocate([3]float64{0, 4.5, 0})
	follower.mover.Relocate([3]float64{0, 1, 0})
	follower.bot = &heroBot{follow: true, owner: owner, drive: &botDrive{}}
	var cmd commands.Command
	m.drive(follower, &cmd, m.tick)
	if !follower.bot.drive.paused {
		t.Fatal("the walker did not hold on the floor beneath its airborne goal")
	}
}

func TestABotReplansWhenTheTargetMovesToAnotherFloor(t *testing.T) {
	s := newSceneTuned(t, [2]int{1, 0}, nil, sceneHero{"Owner", guidname.HeroTracer, 0})
	m := s.a.m
	previous := [3]float64{5, 1, 0}
	above := [3]float64{5, 6, 0}
	d := botDrive{goal: previous, planned: 1, bestTick: 1, way: [][3]float64{{2, 1, 0}, previous}}
	d.toward(m, [3]float64{0, 1, 0}, above, 2)
	if d.planned != 2 || d.goal != above {
		t.Fatal("the walker reused its route after the target changed floors")
	}
}
