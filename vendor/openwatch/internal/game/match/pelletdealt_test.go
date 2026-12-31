// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Catches: a shotgun whose pellets are projectiles (Doomfist's Hand Cannon, Roadhog's Scrap Gun) telling "damage dealt" once a
// pellet, so the shooter's graph 0x1C7 played its hit sound (n120) once a pellet, many at once, where a hitscan shotgun's
// pellets are told once a shot (combat.strike). One press at a body 8 m ahead must tell it once, with more than a pellet's damage.
func TestAShotgunsProjectilePelletsTellOneDamageDealtAShot(t *testing.T) {
	t.Parallel()
	for _, hero := range []string{"Doomfist", "Roadhog"} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
				sceneHero{"Shooter", heroNamed(t, hero), 0}, sceneHero{"Target", tankHero, 1})
			a, o := s.order[0], s.order[1]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(o, a, [3]float64{0, 0, 8})
			told := 0
			next := a.bodyScript.Comp.Ran
			a.bodyScript.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
				if next != nil {
					next(inst, node)
				}
				if inst.Graph.Index == 0x1C7 && node.Pos == 1 { // the server-only entry of "damage dealt"
					told++
				}
			}
			s.drive(0.5, actor{a, steady(input{held: true})}, actor{o, steady(input{})})
			at := o.mover.Position
			at[1] += 1.2
			yaw, pitch, _ := toward(a, at)
			before := healthOf(s, o)
			s.drive(0.05, actor{a, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch})}, actor{o, steady(input{})})
			s.drive(0.6, actor{a, steady(input{yaw: yaw, pitch: pitch, held: true})}, actor{o, steady(input{})})
			lost := before - healthOf(s, o)
			if told != 1 || lost <= 15 {
				t.Fatalf("one shot took %.1f and told damage dealt %d times, want once for more than one pellet's damage", lost, told)
			}
		})
	}
}

// Catches: a projectile's direct hit and its blast on one body told as two "damage dealt" in one tick, so graph 0x1C7 played
// its hit sound twice at once: Sigma's Hypersphere (direct 25, implosion 30). One volley at a body 8 m ahead must tell each
// sphere's hit once, with its sum, and Sigma's stat graph 187F must still count the direct hits (n21, stat 0x6C5).
func TestAHypersphereTellsOneDamageDealtForItsDirectHitAndImplosion(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Sigma", heroNamed(t, "Sigma"), 0}, sceneHero{"Target", tankHero, 1})
	a, o := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(o, a, [3]float64{0, 0, 8})
	perTick, directs := map[int]int{}, 0
	next := a.bodyScript.Comp.Ran
	a.bodyScript.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if next != nil {
			next(inst, node)
		}
		switch {
		case inst.Graph.Index == 0x1C7 && node.Pos == 1:
			perTick[s.a.tick]++
		case inst.Graph.Index == 0x187F && node.Pos == 21:
			directs++
		}
	}
	s.drive(0.5, actor{a, steady(input{held: true})}, actor{o, steady(input{})})
	at := o.mover.Position
	at[1] += 1.2
	yaw, pitch, _ := toward(a, at)
	before := healthOf(s, o)
	s.drive(0.05, actor{a, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch})}, actor{o, steady(input{})})
	s.drive(1, actor{a, steady(input{yaw: yaw, pitch: pitch, held: true})}, actor{o, steady(input{})})
	lost := before - healthOf(s, o)
	told := 0
	for tick, n := range perTick {
		told += n
		if n > 1 {
			t.Errorf("tick %d told damage dealt %d times", tick, n)
		}
	}
	if lost < 100 || told != 2 || directs != 2 {
		t.Fatalf("the volley took %.1f, told damage dealt %d times (%v), counted %d direct hits; want 2 spheres' hits told once each and counted", lost, told, perTick, directs)
	}
}
