// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/world"
)

// Catches: the RIP-Tire's detonation. Graph 0x0233 (played on the tire by Junkrat's 0x0232 n27) arms the detonate buttons
// only after its deploy: n73 Wait 1.4 s -> n79 sets #699 -> n25 Wait 0.2 s, whose sub-graph holds n20 (LogicalButton 20,
// primary) and n21 (LogicalButton 37, ult) -> n39 -> the blast n33 (600 at <= #0x679, linear to 50 at #0x186C). A primary
// press 1 s after the cast is before the arm and must do nothing; one at 1.9 s, with the tire rolled toward a foe 6 m
// ahead, must hurt the foe. The tire's script receives its driver's buttons (the steered script, driving.go).
func TestTheRipTireDetonatesOnlyOnceArmedAndHurtsTheFoe(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var hero uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Junkrat" {
			hero = h.GUID
		}
	}
	if hero == 0 {
		t.Skip("no Junkrat in the data")
	}
	sizes := [2]int{2, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) {
		d.Collision = floorLibrary(t, practice(sizes))
	}, sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", tankHero, 1}, sceneHero{"Charlie", tankHero, 0})
	a, foe, ally := s.order[0], s.order[1], s.order[2]
	s.acked = map[*Player]int{}
	idle := []actor{{foe, steady(input{})}, {ally, steady(input{})}}
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 6})
	s.placeFrom(ally, a, [3]float64{-8, 0, -6})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.3, append([]actor{{a, steady(input{})}}, idle...)...)
	f0 := healthOf(s, foe)
	step := func(from, to int, at int) {
		for i := from; i < to; i++ {
			in := input{held: true}
			if i < 3 {
				in.buttons = btnUltimate
			}
			if i >= at && i < at+3 {
				in.buttons |= btnPrimary
			}
			s.drive(0.016, append([]actor{{a, steady(in)}}, idle...)...)
		}
	}
	step(0, 90, 63) // the cast, then a primary press at 1 s: before 0233 n73's 1.4 s
	if a.driving == nil || a.driving.Gone() {
		t.Fatalf("Junkrat does not drive the tire 1.4 s after the cast (driving %v)", a.driving)
	}
	if lost := f0 - healthOf(s, foe); lost != 0 {
		t.Errorf("the foe lost %.0f to a primary pressed before the tire armed, want 0 (0233 n73 Wait 1.4 s)", lost)
	}
	step(90, 180, 120) // armed at ~1.6 s; the press at 1.9 s detonates
	lost := f0 - healthOf(s, foe)
	if lost < 50 {
		t.Errorf("the foe lost %.0f to the armed tire's detonation, want the blast's 50..600 (0233 n48)", lost)
	}
	if a.driving != nil {
		t.Errorf("Junkrat still drives the tire after its detonation (0233 n113 DestroyEntity, n15 message back)")
	}
}

// Catches: a shot of the player's own body ended with no hit once the player drove a pet (projectiles.Shot.shooterHere took
// only the driven body as the shooter's). A frag in flight when Junkrat casts the RIP-Tire went mid-air: the server's frag
// ended with its drawn shot, and his client got a destroy with no state, so the copy vanished with no explosion.
func TestAFragInFlightKeepsFlyingWhenJunkratDrivesTheTire(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 0}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroGUID(t, testDeps(t), "Junkrat"), 0})
	j := s.order[0]
	s.acked = map[*Player]int{}
	s.placeFrom(j, j, [3]float64{0, 0, 30})
	if _, err := s.a.m.FillUltimate(j, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.3, actor{j, steady(input{})})
	box := s.a.boxes[j]
	var frag *combat.Rocket
	drove := false
	for i := range 150 {
		in := input{}
		switch {
		case i == 0:
			in.buttons = btnPrimary
		case i >= 10 && i < 13:
			in = input{buttons: btnUltimate, held: true}
		}
		s.drive(0.016, actor{j, steady(in)})
		for _, r := range s.a.m.combat.Rockets() {
			if frag == nil && r.Shot != nil && r.Shooter.Body() == j.Body() {
				frag = r
			}
		}
		drove = drove || (frag != nil && j.driving != nil)
		if frag != nil && !slices.Contains(s.a.m.combat.Rockets(), frag) {
			break
		}
	}
	if frag == nil || !drove {
		t.Fatalf("frag %v, Junkrat drove the tire after the throw: %v", frag != nil, drove)
	}
	shot := frag.Shot
	if !shot.Ended || !shot.HasHit {
		t.Fatalf("the frag ended %v with a hit %v after %.2f s: want it to fly on and explode", shot.Ended, shot.HasHit, frag.Flown)
	}
	for _, u := range box.entities {
		if u.Op == world.OpDestroy && slices.Contains(shot.Created, u.Entity) && u.Ch2 == nil {
			t.Errorf("his copy %08X was destroyed with no state: it vanished with no explosion", u.Entity)
		}
	}
}
