// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: the Dynamite's fire staying on a player for good (issue #687). The burn, graph 0x150F on the player, gives 100 over
// 5 s and is then over: n1's end plug stops the graph, and with it the fire (n6).
func TestTheDynamitesFireGoesWithItsDamage(t *testing.T) {
	t.Parallel()
	const burn = 0x150F
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", heroNamed(t, "Ashe"), 0}, sceneHero{"Bravo", guidname.HeroRoadhog, 1})
	a, h := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(h, a, [3]float64{0, 0, 8})
	s.drive(1, actor{a, steady(input{})}, actor{h, steady(input{})})
	yaw, pitch, _ := toward(a, h.mover.Position)
	s.drive(0.05, actor{a, steady(input{buttons: 0x10, yaw: yaw, pitch: pitch})}, actor{h, steady(input{})})
	began, ended := 0, 0
	var before float64
	for i := 1; i <= 62*10 && ended == 0; i++ {
		s.drive(0.016, actor{a, steady(input{yaw: yaw, pitch: pitch})}, actor{h, steady(input{})})
		switch on := runsGraph(h, burn); {
		case on && began == 0:
			began, before = i, s.a.m.combat.Vitals(h.body).Total()
		case !on && began != 0:
			ended = i
		}
	}
	if began == 0 {
		t.Fatal("the Dynamite set nobody on fire")
	}
	if ended == 0 {
		t.Fatal("the fire is still on the player")
	}
	if on := float64(ended-began) * 0.016; on < 4.9 || on > 5.3 {
		t.Errorf("the fire was on for %.2f s, want 5", on)
	}
	if hurt := before - s.a.m.combat.Vitals(h.body).Total(); hurt < 99.5 || hurt > 100.5 {
		t.Errorf("the fire took %.1f, want 100", hurt)
	}
}
