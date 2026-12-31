// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
)

func TestAFillerTakesAVisibleFoeBeforeItsOccludedTargetsGraceExpires(t *testing.T) {
	t.Parallel()
	sizes := [2]int{2, 2}
	wall := block{45, 50, 1, 8, 46, 47}
	s := newSceneTuned(t, sizes, serverOnly(func(d *Deps) {
		d.Collision = solidLibrary(t, practice(sizes), blockTriangles(wall))
	}), sceneHero{"Filler", strikeHero, 0}, sceneHero{"Ally", strikeHero, 0},
		sceneHero{"Held foe", strikeHero, 1}, sceneHero{"Other foe", strikeHero, 1})
	bot, ally, held, other := s.order[0], s.order[1], s.order[2], s.order[3]
	bot.bot = &heroBot{fill: true, level: 3}
	bot.mover.Relocate([3]float64{40, 1, 40})
	ally.mover.Relocate([3]float64{39, 1, 44})
	held.mover.Relocate([3]float64{40, 1, 49})
	other.mover.Relocate([3]float64{54, 1, 53})
	m := s.a.m
	// The Range graph can add its own training partner while the scene spawns.
	m.players = s.order
	br := &botBrain{engine: driver.NewAIEngine(m.deps.Names.AI()), target: held.body}
	m.trackTarget(bot, held.body, true, true)
	held.mover.Relocate([3]float64{51, 1, 53})
	if m.seesFoe(bot, held.body, aiSight) || m.seesFoe(bot, other.body, aiSight) {
		t.Fatal("the test wall did not conceal both enemies")
	}
	if got := m.skilledTarget(bot, br, bot.bot.skill(), aiSight); got != held.body || m.mindOf(bot).visible {
		t.Fatalf("with only an ally visible, held foe = %X, visible %v", got, m.mindOf(bot).visible)
	}

	other.mover.Relocate([3]float64{37, 1, 48})
	if !m.seesFoe(bot, other.body, aiSight) {
		t.Fatal("the new enemy position is still hidden")
	}
	m.mindOf(bot).nextScan = m.tick
	if got := m.skilledTarget(bot, br, bot.bot.skill(), aiSight); got != other.body {
		t.Fatalf("fresh scan chose %X, want the visible enemy %X ahead of ally %X and occluded foe %X", got, other.body, ally.body, held.body)
	}
}
