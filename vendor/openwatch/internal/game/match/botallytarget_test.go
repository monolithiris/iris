// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

func TestLucioFillerPublishesItsAuthoredAllyTarget(t *testing.T) {
	t.Parallel()
	sizes := [2]int{3, 1}
	const (
		attackVar = 2299 // 0C6F n17 writes the attack target from message 0x79.
		allyVar   = 7126 // n18 writes the ally target.
	)
	wall := block{45, 50, 1, 8, 46, 47}
	s := newSceneTuned(t, sizes, serverOnly(func(d *Deps) {
		d.Collision = solidLibrary(t, practice(sizes), blockTriangles(wall))
	}), sceneHero{"Lucio", heroNamed(t, "Lúcio"), 0},
		sceneHero{"Healthy ally", strikeHero, 0}, sceneHero{"Hurt ally", strikeHero, 0},
		sceneHero{"Enemy", strikeHero, 1})
	bot, healthy, hurt, enemy := s.order[0], s.order[1], s.order[2], s.order[3]
	bot.bot = &heroBot{fill: true, level: 2}

	botAt, enemyAt := [3]float64{40, 1, 40}, [3]float64{40, 1, 52}
	clearHealthy, clearHurt := [3]float64{37, 1, 48}, [3]float64{31, 1, 54}
	blockedHurt, distant := [3]float64{51, 1, 53}, [3]float64{26, 1, 73}
	check := func(label string, healthyAt, hurtAt [3]float64, wantAlly uint32, wantHurtVisible bool) {
		t.Helper()
		var gotAlly, gotFireAlly, gotGraphAttack, gotAttack, gotSharedAttack uint32
		var graphReadsAlly, healthyVisible, hurtVisible bool
		for range 24 {
			bot.mover.Relocate(botAt)
			bot.mover.Yaw = 0
			healthy.mover.Relocate(healthyAt)
			hurt.mover.Relocate(hurtAt)
			enemy.mover.Relocate(enemyAt)
			for i, p := range []*Player{healthy, hurt, enemy} {
				v := s.a.m.combat.VitalsOf(p)
				v.Now[0] = v.Most[0] * [...]float64{0.85, 0.30, 0.20}[i]
			}
			s.a.step()
			br := bot.bot.brain
			if br == nil || br.failed {
				continue
			}
			inst := br.script.Comp.Running(soundwaveControllerGraph)
			if inst == nil {
				continue
			}
			if ref := inst.FindVar(expr.InstanceScope, allyVar, false); ref != nil {
				gotAlly = expr.ToEntity(ref.Value())
			}
			gotFireAlly, _ = br.fireTarget(bot.entity)(bot.entity, 1)
			gotAttack, _ = br.fireTarget(bot.entity)(bot.entity, 0)
			if ref := inst.FindVar(expr.InstanceScope, attackVar, false); ref != nil {
				gotGraphAttack = expr.ToEntity(ref.Value())
			}
			if ref := br.script.Comp.EntityVar(driver.AITargetEntity, false); ref != nil {
				gotSharedAttack = expr.ToEntity(ref.Value())
			}
			healthyVisible = br.engine.Sees(healthy.body)
			hurtVisible = br.engine.Sees(hurt.body)
			consumer := inst.NodeState(inst.Graph.Node(58)) // reached while n57 finds its selected ally under half health.
			graphReadsAlly = consumer != nil && consumer.Active
			if gotAlly == wantAlly && gotFireAlly == wantAlly && gotGraphAttack == enemy.body && gotAttack == enemy.body && gotSharedAttack == enemy.body &&
				healthyVisible && hurtVisible == wantHurtVisible && (wantAlly != hurt.body || graphReadsAlly) {
				return
			}
		}
		t.Fatalf("%s: graph ally %08X, fire-control ally %08X, want %08X; graph attack %08X, attack slot %08X, shared attack %08X, want %08X; healthy ally visible %v; hurt ally visible %v, want %v; graph heal branch %v",
			label, gotAlly, gotFireAlly, wantAlly, gotGraphAttack, gotAttack, gotSharedAttack, enemy.body, healthyVisible, hurtVisible, wantHurtVisible, graphReadsAlly)
	}
	check("lower health", clearHealthy, clearHurt, hurt.body, true)
	check("blocked ally", clearHealthy, blockedHurt, healthy.body, false)
	check("outside 30 m", distant, blockedHurt, 0, false)
}
