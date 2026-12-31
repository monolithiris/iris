// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

func TestZenyattaFillerCastsAuthoredHarmony(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{2, 1}, serverOnly(nil),
		sceneHero{"Zenyatta", heroNamed(t, "Zenyatta"), 0},
		sceneHero{"Ally", strikeHero, 0}, sceneHero{"Enemy", tankHero, 1})
	bot, ally, enemy := s.order[0], s.order[1], s.order[2]
	s.placeFrom(bot, bot, [3]float64{0, 0, 30})
	s.placeFrom(ally, bot, [3]float64{9, 0, 1})
	s.placeFrom(enemy, bot, [3]float64{0, 0, 20})
	bot.mover.Yaw = 0
	vitals := s.a.m.combat.VitalsOf(ally)
	vitals.SetTotal(vitals.MostTotal() * 0.4)
	hurt := vitals.Total()
	bot.bot = &heroBot{fill: true, level: 2}

	var picked, received, target, attack uint32
	var turned, sawAlly, face, aura bool
	var yaw int
	last, snap := 0, 0.0
	bodyVar := func(inst *runtime.Instance, id int) uint32 {
		if inst != nil {
			if v := inst.FindVar(expr.InstanceScope, id, false); v != nil {
				return expr.ToEntity(v.Value())
			}
		}
		return 0
	}
	for range 120 {
		s.a.step()
		br := bot.bot.brain
		if br == nil || br.failed || bot.bodyScript == nil {
			continue
		}
		controller := br.script.Comp.Running(0x0BBB)
		if controller == nil {
			t.Fatal("Zenyatta's stock controller graph is missing")
		}
		picked = bodyVar(controller, 7152) // 0BBB n44, the target-change message for slot 1.
		sawAlly = sawAlly || br.engine.Sees(ally.body)
		if state := controller.NodeState(controller.Graph.Node(21)); state != nil && state.Active {
			face = true
		}
		if cmd := bot.lastCommand; cmd != nil {
			yaw = cmd.Yaw
			if face {
				snap = max(snap, math.Abs(math.Remainder(float64(yaw-last)*2*math.Pi/65536, 2*math.Pi)))
			}
			last = yaw
			turned = turned || yaw > 8000 && yaw < 22000 // the graph sends the orb within 37 degrees of the ally (0BBB n22, cosine 0.8), at 84
		}
		if v := br.script.Comp.EntityVar(driver.AITargetEntity, false); v != nil {
			attack = expr.ToEntity(v.Value())
		}
		body := bot.bodyScript.Comp.Running(0x02F3)
		received, target = bodyVar(body, 7128), bodyVar(body, 1606) // only the 05EA entry sets #7128.
		aura = ally.bodyScript != nil && slices.ContainsFunc(ally.bodyScript.Comp.Auras(), func(inst *runtime.Instance) bool {
			return inst.Aura == 0x04A00000000001B9
		})
		if picked == ally.body && turned && received == ally.body && target == ally.body && aura && vitals.Total() > hurt && attack == enemy.body {
			if limit := 6*world.TickSeconds + 0.01; snap > limit { // the engage state's 6 rad/s, under level 2's 360 degrees
				t.Errorf("she turned %.2f rad in a frame to face the ally, want at most %.2f", snap, limit)
			}
			return
		}
	}
	t.Fatalf("Harmony to ally %08X: selected %08X (seen %v), face state %v, turned %v (last yaw %d), received %08X, target %08X, aura %v, health %.1f (was %.1f), attack target %08X (want %08X)",
		ally.body, picked, sawAlly, face, turned, yaw, received, target, aura, vitals.Total(), hurt, attack, enemy.body)
}
