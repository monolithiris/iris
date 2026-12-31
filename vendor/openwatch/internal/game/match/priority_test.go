// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/gamehost"
)

// Catches: a Set a priority order (nodes.CharacterPriorityClass) left off the target's mover, or a body of higher priority
// still stopped by one of lower priority, or the lower one no longer
// meeting the higher.
func TestAHigherPriorityBodyIsNotStoppedByALowerOne(t *testing.T) {
	t.Parallel()
	s, p := botScene(t, chargeHero)
	b := spawnBotOf(t, s, p, chargeHero, gamehost.BotOptions{Team: gamehost.BotEnemy})
	s.drive(0.1, actor{p, steady(input{})})
	meets := func(who, other *Player) bool {
		for _, o := range s.a.m.obstaclesFor(who, commands.Command{}) {
			if o.Shape == nil && who.mover.Meets(o) && math.Abs(float64(o.A[0])-other.mover.Position[0]) < 0.01 && math.Abs(float64(o.A[2])-other.mover.Position[2]) < 0.01 {
				return true
			}
		}
		return false
	}
	if !meets(p, b) || !meets(b, p) {
		t.Fatalf("before the order: %v %v, want both", meets(p, b), meets(b, p))
	}
	s.a.m.takeOrder(nodes.Order{Class: nodes.CharacterPriorityClass, Source: p.body,
		Fields: map[string]expr.Value{"m_targets": expr.Array{expr.Entity{ID: p.body}}, "m_priority": 1}})
	if p.mover.Priority() != 1 {
		t.Fatalf("the priority after the order: %d", p.mover.Priority())
	}
	if meets(p, b) || !meets(b, p) {
		t.Fatalf("priority 1 against 0: the player meets the bot %v (want false), the bot the player %v (want true)", meets(p, b), meets(b, p))
	}
}

// Catches: a Set a priority order on a training bot left off it (and off the mover of a push's flight), or its solve still
// meeting a player body of lower priority.
func TestATrainingBotTakesItsPriority(t *testing.T) {
	t.Parallel()
	a, _, b, _ := knockBotScene(t, "Reinhardt", 0.3, nil)
	before := len(a.m.botObstacles(b))
	a.m.takeOrder(nodes.Order{Class: nodes.CharacterPriorityClass, Source: b.Entity,
		Fields: map[string]expr.Value{"m_targets": expr.Array{expr.Entity{ID: b.Entity}}, "m_priority": 2}})
	if a.m.botPriority[b] != 2 {
		t.Fatalf("the bot's priority after the order: %d", a.m.botPriority[b])
	}
	if after := len(a.m.botObstacles(b)); before == 0 || after != 0 {
		t.Fatalf("the bot's obstacles before %d and after %d, want some and none (the player is at 0)", before, after)
	}
	if mv := a.m.botMover(b); mv == nil || mv.Priority() != 2 {
		t.Fatalf("the bot's flight mover: %v", mv)
	}
}
