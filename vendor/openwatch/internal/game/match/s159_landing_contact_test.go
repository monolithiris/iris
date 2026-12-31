// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
)

// s159Fire has the scene's first player fire buttons for three frames, pitched down, and calls each after every tick with the
// tick and the player's rockets in flight.
func s159Fire(t *testing.T, hero string, buttons, pitch int, ult bool, ticks int, each func(s *scene, tick int, rockets []*combat.Rocket)) {
	t.Helper()
	deps := testDeps(t)
	sizes := [2]int{1, 0}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) }, sceneHero{"Alpha", heroGUID(t, deps, hero), 0})
	a := s.order[0]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	if ult {
		if _, err := s.a.m.FillUltimate(a, 1); err != nil {
			t.Fatal(err)
		}
		s.a.run(0.016)
	}
	base := uint32(s.a.tick)
	if a.lastCommand != nil {
		base = a.lastCommand.Frame
	}
	for i := range ticks {
		b := 0
		if i < 3 {
			b = buttons
		}
		a.TakeCommands([]commands.Command{{Frame: base + uint32(i) + 1, Buttons: b, Pitch: pitch, Subframe: commands.NoSubframe}})
		s.a.run(0.016)
		var mine []*combat.Rocket
		for _, r := range s.a.m.combat.Rockets() {
			if r.Shooter != nil && r.Shooter.Body() == a.Body() {
				mine = append(mine, r)
			}
		}
		each(s, s.a.tick, mine)
	}
}

// TestGravitonSurgeOpensWhereItsOrbSticks: Zarya's Graviton Surge volley (0x25F n1) has a stick block with no fuse (null, -1)
// and a hold of 1 s, and a landing spec (STUStatescriptWeaponProjectileSpawn, entity 0x3E2) with m_spawnOnFloorContact (and
// the wall, ceiling and object flags) set: the surge opens at the orb's contact with the floor, in the tick it sticks. Fails
// while the landing waits for the flight's end: the hold let the orb go 1 s (63 ticks) after it met the floor, and the field
// opened then (s159).
func TestGravitonSurgeOpensWhereItsOrbSticks(t *testing.T) {
	t.Parallel()
	stuck, opened := -1, -1
	s159Fire(t, "Zarya", 0x20, 3000, true, 60, func(s *scene, tick int, rockets []*combat.Rocket) {
		for _, r := range rockets {
			if r.Stuck && stuck < 0 {
				stuck = tick
			}
		}
		if opened < 0 && len(s.madeOf(guidname.EntityGravitonSurge)) > 0 {
			opened = tick
		}
	})
	if stuck < 0 {
		t.Fatal("the orb never stuck")
	}
	if opened != stuck {
		t.Fatalf("the orb stuck in tick %d, the surge opened in tick %d, want the same tick", stuck, opened)
	}
}

// TestHelixRocketExplodesInTheTickItMeetsTheFloor: Soldier: 76's Helix rocket (0x254 n38: 50 m/s, no gravity, an explosion
// block with the floor flag) fired 17 degrees down from 1.55 m over the floor holds still in the tick it is made in (as the
// client's, idle/framed) and meets the floor after distance/speed of flight: it ends, with its blast, in the step that flight
// time falls in, not a tick later.
func TestHelixRocketExplodesInTheTickItMeetsTheFloor(t *testing.T) {
	t.Parallel()
	var r *combat.Rocket
	made, gone := -1, -1
	s159Fire(t, "Soldier: 76", 0x02, 3000, false, 30, func(s *scene, tick int, rockets []*combat.Rocket) {
		if r == nil && len(rockets) > 0 {
			r, made = rockets[0], tick
		}
		if r != nil && gone < 0 && !slices.Contains(rockets, r) {
			gone = tick
		}
	})
	if r == nil || gone < 0 {
		t.Fatal("no rocket, or it never ended")
	}
	if r.Direction[1] >= 0 {
		t.Fatalf("the rocket flew up (%v)", r.Direction)
	}
	flight := (r.Start[1] - 1) / -r.Direction[1] / r.Speed / 0.016
	if want := made + int(math.Ceil(flight)); gone != want {
		t.Fatalf("made in tick %d, %.2f ticks of flight to the floor, ended in tick %d, want %d", made, flight, gone, want)
	}
}

// TestAHeldHitIsFinishedForItsOwnerInTheTickOfTheHit: Soldier: 76's Helix rocket copies hold their hits (the visual's m_delayCollisionEffectsBasedOnLatency,
// ): the owner's client plays the explosion only on the server's state, so its destroy with the
// finished state goes in the tick the server's rocket met the floor (the shot confirmed by then: every frame acknowledged).
// Fails while it waits the release margin (projectiles.release_margin, 6 ticks) after the hit (s159).
func TestAHeldHitIsFinishedForItsOwnerInTheTickOfTheHit(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	sizes := [2]int{1, 0}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) }, sceneHero{"Alpha", heroGUID(t, deps, "Soldier: 76"), 0})
	a := s.order[0]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.acked = map[*Player]int{}
	box := a.out.(*reelTap).out.(*testBox)
	look := input{pitch: 1000}
	s.drive(0.3, actor{a, steady(look)})
	var r *combat.Rocket
	gone, destroyed := -1, -1
	queued := len(box.entities)
	for i := range 60 {
		in := look
		if i == 0 {
			in.buttons = 0x02
		}
		s.drive(0.016, actor{a, steady(in)})
		for _, x := range s.a.m.combat.Rockets() {
			if r == nil && x.Shooter != nil && x.Shooter.Body() == a.Body() {
				r = x
			}
		}
		if r != nil && gone < 0 && !slices.Contains(s.a.m.combat.Rockets(), r) {
			gone = s.a.tick
		}
		for _, u := range box.entities[queued:] {
			if destroyed < 0 && u.Op == world.OpDestroy && u.Ch2 != nil && u.Entity>>28 == 0xA {
				destroyed = s.a.tick
			}
		}
		queued = len(box.entities)
	}
	if r == nil || gone < 0 {
		t.Fatal("no rocket, or it never ended")
	}
	if destroyed != gone {
		t.Fatalf("the rocket hit in tick %d, its owner's copy was finished in tick %d, want the same tick", gone, destroyed)
	}
}
