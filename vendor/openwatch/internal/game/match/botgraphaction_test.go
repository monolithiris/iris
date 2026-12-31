// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/commands"
	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// soundwaveControllerGraph is Lúcio's AI graph (n39 presses Soundwave).
const soundwaveControllerGraph = 0x0C6F

func TestLucioFillerUsesItsAuthoredSoundwave(t *testing.T) {
	t.Parallel()
	s, bot, enemy := pair(t, heroNamed(t, "Lúcio"), [3]float64{0, 0, 3})
	bot.bot = &heroBot{fill: true, level: 2}
	start := bot.mover.Position
	var requested, commanded bool
	var enemyTarget, heldTarget, receivedTarget uint32
	var enemySeen bool
	var receivedSlot expr.Value
	visited := map[int]bool{}
	for range 3 * 62 {
		bot.mover.Relocate(start)
		bot.mover.Yaw = 0
		enemy.mover.Relocate([3]float64{start[0], start[1], start[2] + 3})
		s.a.step()
		br := bot.bot.brain
		if br == nil || br.failed {
			continue
		}
		inst := br.script.Comp.Running(soundwaveControllerGraph)
		if inst == nil || inst.Graph.Node(39) == nil {
			t.Fatal("Lúcio's AI has no Soundwave request at 0C6F n39")
		}
		for _, pos := range []int{9, 15, 37, 38, 40, 39} {
			if state := inst.NodeState(inst.Graph.Node(pos)); state != nil && state.Active {
				visited[pos] = true
			}
		}
		requested = visited[39]
		heldTarget = br.target
		enemySeen = enemySeen || br.engine.Sees(enemy.body)
		if target := inst.FindVar(expr.InstanceScope, 2299, false); target != nil {
			enemyTarget = expr.ToEntity(target.Value())
		}
		if received := inst.FindVar(expr.InstanceScope, 7151, false); received != nil {
			receivedTarget = expr.ToEntity(received.Value())
		}
		if slot := inst.FindVar(expr.InstanceScope, 775, false); slot != nil {
			receivedSlot = slot.Value()
		}
		if mind := bot.bot.mind; mind != nil && mind.pressed["boop"] != 0 {
			t.Fatal("the filler chose the handwritten Soundwave tactic")
		}
		if c := bot.lastCommand; requested && c != nil && c.Buttons&commands.Secondary != 0 {
			commanded = true
		}
		if commanded && bot.bodyScript != nil {
			if cooldown := bot.bodyScript.Comp.EntityVar(6300, false); cooldown != nil && expr.Float(cooldown.Value()) > 0 {
				return
			}
		}
	}
	t.Fatalf("Soundwave did not enter cooldown: request %v, command %v, target %08X, event (%v, %08X), graph enemy %08X, nearby enemy %08X seen %v, active nodes %v",
		requested, commanded, heldTarget, receivedSlot, receivedTarget, enemyTarget, enemy.body, enemySeen, visited)
}

func TestHeroGraphButtonsHoldAndPressOnceOnTheirPawn(t *testing.T) {
	t.Parallel()
	const pawn = 3
	brain := &botBrain{}
	held := driver.ButtonPress{Key: [3]int{1, 39, 1}, Button: 29, Entity: pawn}
	single := driver.ButtonPress{Key: [3]int{2, 32, 1}, Button: 14, Entity: pawn, Single: true}
	other := driver.ButtonPress{Key: [3]int{3, 4, 1}, Button: 20, Entity: pawn + 1}
	const reload = 0x400
	const mask = commands.Secondary | reload | commands.Fire
	requests := []driver.ButtonPress{held, single, other}
	if got := brain.graphActionBits(pawn, requests, mask); got != commands.Secondary|reload {
		t.Fatalf("first command bits = %X", got)
	}
	if got := brain.graphActionBits(pawn, requests, mask); got != commands.Secondary {
		t.Fatalf("held command bits = %X", got)
	}
	if got := brain.graphActionBits(pawn, requests[1:], mask); got != 0 {
		t.Fatalf("released command bits = %X", got)
	}
	requests[1].Key[2]++
	if got := brain.graphActionBits(pawn, requests[1:], mask); got != reload {
		t.Fatalf("next activation bits = %X", got)
	}
}

func TestHeroPropertySelectorAppliesOnlyToItsAuthoredSlot(t *testing.T) {
	t.Parallel()
	brain := &botBrain{engine: driver.NewAIEngine(expr.AINames{})}
	brain.requestHeroAI(nodes.AIState{
		Class:  "STUStatescriptStateTargetSelectorProperty",
		Fields: map[string]expr.Value{},
		Read: func(field string, _ int, _ expr.Value) expr.Value {
			switch field {
			case "m_targetingID":
				return 1
			case "m_remoteCondition", "m_rejectIfTrue":
				return true
			}
			return nil
		},
	}, true)
	candidate := entities.Candidate{Entity: 3, Visible: true}
	if _, ok := entities.TargetSelectors(brain.engine, 0).Rate(2, candidate, nil); !ok {
		t.Fatal("slot 0 rejected the candidate")
	}
	if _, ok := entities.TargetSelectors(brain.engine, 1).Rate(2, candidate, nil); ok {
		t.Fatal("slot 1 accepted the candidate")
	}
}
