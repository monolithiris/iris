// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// Catches: Torbjörn's Forge Hammer that did not repair his turret (s109, user report). The swing's repair search (0x168C n33,
// state 19: radius 1.5 m about 1 m over his feet, a 20 degree cone along his aim, his own built turret by kind 0x8000 and #679e)
// lists the turret in #375, n36 sends it 0x8F while it is hurt (n6) and the turret's 1688 n16 heals it (n19). The search's cone
// test refused a turret he aimed at in its middle: its centre is 0.6 m under his eye, so the turret's centre lay 23 degrees off
// the axis, while the client takes every body that touches the axis ahead of the centre. He
// builds the turret, it loses 100 health, he takes out his hammer (weapon 2) 1.5 m from it, aims at its middle and swings for
// 2 s: the turret must be whole again on the server and in his client's view.
func TestS109HammerRepairsHisTurret(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", heroNamed(t, "Torbjörn"), 0}, sceneHero{"Bravo", heroNamed(t, "Soldier: 76"), 1})
	a, foe := s.order[0], s.order[1]
	view := viewOf(t, s.a, a)
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{10, 0, 0})
	look := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	s.drive(0.05, actor{a, steady(input{buttons: btnShift, pitch: 4000})}, actor{foe, steady(input{})})
	s.drive(6, actor{a, steady(look)}, actor{foe, steady(input{})})
	made := torbTurretOf(s)
	if made == nil {
		t.Fatalf("no turret stands after the deploy")
	}
	v := s.a.m.combat.Vitals(made.ID)
	if v == nil {
		t.Fatalf("the turret %d has no health", made.ID)
	}
	full := v.Total()
	if full <= 0 || full < v.MostTotal()-1e-6 {
		t.Fatalf("the turret has %g of %g health 6 s after the deploy, want built to full", full, v.MostTotal())
	}
	v.Damage(100) // an enemy's damage (a shot at a made entity is OPEN cl1: TestAShotHurtsAnEnemyTurret)
	hurt := v.Total()
	at := [3]float64{made.Position.X, made.Position.Y + 0.4, made.Position.Z}
	here := a.mover.Position
	s.placeFrom(a, a, [3]float64{at[0] + 1.5 - here[0], 0, at[2] - here[2]})
	yaw, pitch, _ := toward(a, at)
	s.drive(1, actor{a, steady(input{action: 2, yaw: yaw, pitch: pitch, held: true})}, actor{foe, steady(input{})})
	if seen, _, known := view.Health(made.ID); !known || math.Abs(seen-hurt) > 0.5 {
		t.Fatalf("his client shows the hurt turret with %.1f health (known %v), the server holds %.1f", seen, known, hurt)
	}
	s.drive(2, actor{a, steady(input{buttons: btnPrimary, yaw: yaw, pitch: pitch, held: true})}, actor{foe, steady(input{})})
	s.drive(0.3, actor{a, steady(input{yaw: yaw, pitch: pitch, held: true})}, actor{foe, steady(input{})})
	after := v.Total()
	seen, most, known := view.Health(made.ID)
	t.Logf("turret %d: full %.1f, hurt %.1f, after the swings %.1f; his client shows %.1f of %.1f", made.ID, full, hurt, after, seen, most)
	if after < full-1e-6 {
		t.Fatalf("the hammer's swings at his turret left it at %.1f (hurt %.1f), want %.1f", after, hurt, full)
	}
	if !known || math.Abs(seen-after) > 0.5 {
		t.Fatalf("his client shows the repaired turret with %.1f health (known %v), the server holds %.1f", seen, known, after)
	}
}
