// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: Ashe's Dynamite hurting her teammates. It is thrown at the floor ahead, an ally and a foe stand a metre on either side
// of where it lies, and its fuse sets it off: the foe is hurt, the ally is not, Ashe is (the graph's search 0x1502 n58 takes
// the non-allies and its owner). The projectile entity carries its owner's team.
func TestAshesDynamiteSparesAllies(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{2, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{2, 1})) },
		sceneHero{"Alpha", heroNamed(t, "Ashe"), 0}, sceneHero{"Ally", tankHero, 0}, sceneHero{"Foe", tankHero, 1})
	a, ally, foe := s.order[0], s.order[1], s.order[2]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(ally, a, [3]float64{-6, 0, 0})
	s.placeFrom(foe, a, [3]float64{6, 0, 0})
	look := input{pitch: 4000, held: true}
	idle := func(p *Player) actor { return actor{p, steady(input{})} }
	s.drive(0.3, actor{a, steady(look)}, idle(ally), idle(foe))
	press := look
	press.buttons, press.held = 0x10, false
	s.drive(0.05, actor{a, steady(press)}, idle(ally), idle(foe))
	s.drive(0.6, actor{a, steady(look)}, idle(ally), idle(foe))
	var at [3]float64
	found := false
	for _, m := range s.madeAll() {
		if m.Definition&0xFFFF == 0x2533 && !m.Gone() && !m.Died() {
			at, found = [3]float64{m.Position.X, m.Position.Y, m.Position.Z}, true
		}
	}
	if !found {
		t.Fatal("no Dynamite lies after the throw")
	}
	here, _ := a.steered()
	off := func(dx float64) [3]float64 {
		return [3]float64{at[0] - here.Position[0] + dx, 0, at[2] - here.Position[2]}
	}
	s.placeFrom(ally, a, off(-1))
	s.placeFrom(foe, a, off(1))
	fullA, fullAlly, fullFoe := healthOf(s, a), healthOf(s, ally), healthOf(s, foe)
	const burn = 0x150F
	s.drive(3, actor{a, steady(look)}, idle(ally), idle(foe))
	if !runsGraph(a, burn) || !runsGraph(foe, burn) || runsGraph(ally, burn) {
		t.Fatal("the burn must run on Ashe and the foe only")
	}
	s.drive(4, actor{a, steady(look)}, idle(ally), idle(foe))
	if runsGraph(a, burn) || runsGraph(foe, burn) {
		t.Fatal("the fire effect still runs after the five seconds of damage")
	}
	lostA, lostAlly, lostFoe := fullA-healthOf(s, a), fullAlly-healthOf(s, ally), fullFoe-healthOf(s, foe)
	t.Logf("dynamite at %.2f %.2f %.2f; lost: Ashe %.0f, ally %.0f, foe %.0f", at[0], at[1], at[2], lostA, lostAlly, lostFoe)
	if lostFoe <= 0 {
		t.Fatalf("the foe beside the Dynamite was not hurt (lost %.0f)", lostFoe)
	}
	if lostA <= 0 {
		t.Fatalf("Ashe beside her own Dynamite was not hurt (0x1502 n58 takes in its owner)")
	}
	if lostAlly != 0 {
		t.Fatalf("the ally beside the Dynamite lost %.0f", lostAlly)
	}
}
