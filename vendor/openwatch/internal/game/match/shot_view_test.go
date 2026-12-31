// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/combat"
)

// hanzoFullDraw has Hanzo draw an arrow along +z with the commands' view delay, a foe standing 6 m ahead, up to the frame that looses
// it. Before the release, before is told the scene.
func hanzoFullDraw(t *testing.T, delay int, before func(s *scene, a *Player)) (s *scene, a, foe *Player, idle actor) {
	t.Helper()
	sizes := [2]int{1, 1}
	hero, soldier := heroGUID(t, testDeps(t), "Hanzo"), heroGUID(t, testDeps(t), "Soldier: 76")
	s = newSceneTuned(t, sizes, func(d *Deps) {
		d.Collision = solidLibrary(t, practice(sizes), stormWall(40))
	}, sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", soldier, 1})
	a, foe = s.order[0], s.order[1]
	home, _ := a.steered()
	s.placeFrom(a, a, [3]float64{-home.Position[0], 0, -home.Position[2]})
	s.placeFrom(foe, a, [3]float64{0, 0, 6})
	idle = actor{foe, steady(input{})}
	s.drive(0.3, actor{a, steady(input{delay: delay})}, idle)
	s.drive(0.9, actor{a, steady(input{buttons: btnPrimary, held: true, delay: delay})}, idle)
	if before != nil {
		before(s, a)
	}
	s.drive(0.016, actor{a, steady(input{delay: delay})}, idle)
	return s, a, foe, idle
}

// arrowOf is the first of the player's projectiles in flight, with no more than half a second of waiting for it.
func arrowOf(s *scene, a *Player, delay int, idle actor) *combat.Rocket {
	for range 30 {
		for _, r := range s.a.m.combat.Rockets() {
			if r.Shooter == combat.Combatant(a) {
				return r
			}
		}
		s.drive(0.016, actor{a, steady(input{delay: delay})}, idle)
	}
	return nil
}

// Catches: a shot starting at the body's standing eye while the mover's is elsewhere, so that the client's eye and the server's parted by
// the spring's offset of a landing or the step up of a stair, and by the offset a state gives the eye. CODE: the eye of a shot is the
// mover's eye height, spring and offset included (mover.EyeHeight), through the aim record's setter.
func TestAShotLeavesFromTheMoversEye(t *testing.T) {
	t.Parallel()
	start := func(offset float64) (float64, float64) {
		s, a, _, idle := hanzoFullDraw(t, 0, func(s *scene, a *Player) { a.mover.SetEyeOffset(offset) })
		r := arrowOf(s, a, 0, idle)
		if r == nil {
			t.Fatal("no arrow")
		}
		return r.Start[1], a.mover.Position[1]
	}
	still, feet := start(0)
	raised, raisedFeet := start(0.7)
	if got := (raised - raisedFeet) - (still - feet); math.Abs(got-0.7) > 0.01 {
		t.Fatalf("an eye 0.7 m higher started the shot %.3f m higher", got)
	}
}

// Catches: a projectile the shooter's client predicted casting at the bodies where they stand now, when the client cast its copy at them
// where it drew them, so that a hit on its screen did nothing. CODE: the client's flight entry keeps the view delay of its launch (+0x70:
// , for a shooter who is the local player and a volley with m_localPrediction) and each step's frame (+0xD8), and casts at the
// others' movement rings at that frame's time less the delay.
func TestAPredictedArrowMeetsABodyWhereItsShootersClientDrewIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		delay int
		goes  bool
		hits  bool
	}{
		{"a foe standing still, no view delay", 0, false, true},
		{"a foe gone at the launch, no view delay", 0, true, false},
		{"a foe gone at the launch, drawn 200 ms behind", 200, true, true},
	} {
		s, a, foe, idle := hanzoFullDraw(t, c.delay, nil)
		health := healthOf(s, foe)
		if arrowOf(s, a, c.delay, idle) == nil {
			t.Fatalf("%s: no arrow", c.name)
		}
		if c.goes {
			at := foe.mover.Position
			foe.mover.Relocate([3]float64{at[0] + 20, at[1], at[2]})
		}
		s.drive(0.5, actor{a, steady(input{delay: c.delay})}, idle)
		if lost := health - healthOf(s, foe); (lost > 0) != c.hits {
			t.Errorf("%s: the foe lost %.1f, want a hit %v", c.name, lost, c.hits)
		}
	}
}
