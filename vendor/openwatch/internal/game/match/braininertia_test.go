// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// keepsRunningBehaviour reports whether an engine keeps a running behaviour of utility 2 on against a challenger of 2.05:
// only with the controller's inertia bonus (0.1) added to the running one's score (nodes.PickBehaviour).
func keepsRunningBehaviour(engine *driver.AIEngine, names expr.AINames) bool {
	deselected := false
	behaviour := func(key [3]int, utility float64, running bool) nodes.AIState {
		return nodes.AIState{Kind: names.Behaviour, Key: key, Event: func(code int) {
			if code == nodes.BehaviourDeselect && running {
				deselected = true
			}
		}, Fields: map[string]expr.Value{
			nodes.BehaviourHolds: true, nodes.BehaviourUtility: utility, nodes.BehaviourSelected: running,
		}}
	}
	engine.Request(behaviour([3]int{-7, -1, 1}, 2, true), true)
	engine.Request(behaviour([3]int{-7, -2, 1}, 2.05, false), true)
	engine.Choose()
	return !deselected
}

// Catches: the engines of a training bot's controller (brainOf) and of a hero bot's (heroBrainOf) made with no inertia
// bonus, where a made controller's engine has its definition's STUAIBehaviorComponent.m_currentScoreInertiaBonus (0.1 on
// every controller of the data: the training bots' 0x1404 and the hero AI 0x1853 among them), so their running behaviour
// gave way to any challenger scoring more than its bare utility.
func TestEveryBotControllersEngineHasItsDefinitionsInertiaBonus(t *testing.T) {
	t.Parallel()
	t.Run("training bot", func(t *testing.T) {
		m := newBenchWith(t, practice([2]int{1, 1}), nil).m
		for _, b := range m.bots {
			br := m.brainOf(b)
			if br == nil {
				continue
			}
			if !keepsRunningBehaviour(br.engine, m.deps.Names.AI()) {
				t.Errorf("the bot %08X's controller dropped its running behaviour for a challenger within its inertia bonus", b.Entity)
			}
			return
		}
		t.Skip("no training bot with an AI in the data")
	})
	t.Run("hero bot", func(t *testing.T) {
		s := &scene{t: t, a: newBenchWith(t, practice([2]int{1, 0}), nil), frames: map[*Player]uint32{}}
		p := s.a.join(1, "A", 0)
		s.order = append(s.order, p)
		s.a.spawn(p)
		s.a.pick(p, heroNamed(t, "Zenyatta"))
		s.drive(2, actor{p, steady(input{})})
		p.bot = &heroBot{dummy: true} // as the Practice Range's computer makes its training partner
		br := s.a.m.heroBrainOf(p)
		if br == nil || br.failed {
			t.Fatal("the hero bot has no AI controller")
		}
		if !keepsRunningBehaviour(br.engine, s.a.m.deps.Names.AI()) {
			t.Error("the hero bot's controller dropped its running behaviour for a challenger within its inertia bonus")
		}
	})
}
