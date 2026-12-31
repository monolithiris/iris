// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/world"
)

// TestTheBioticFieldOpensInTheTickItsCanisterMeetsTheFloor: Soldier: 76's Biotic Field (0x257 n109: the canister 0x72D at 50 m/s
// with gravity 9.8, aimed at his feet 5 m down; its landing spec m_projectileSpawn = 0x3DC with m_spawnOnFloorContact set) opens
// where and when the canister meets the floor, as a landing spec spawns on its contact (s159). Fails while the field waited a
// fixed 12 ticks after the canister's confirmation at the shooter's feet (s162, user: the heal pad delays its placement).
func TestTheBioticFieldOpensInTheTickItsCanisterMeetsTheFloor(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	sizes := [2]int{2, 0}
	soldier := heroGUID(t, deps, "Soldier: 76")
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) }, sceneHero{"Alpha", soldier, 0}, sceneHero{"Bravo", soldier, 0})
	a, b := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(a, b, [3]float64{3, 0, 30})
	s.acked = map[*Player]int{}
	box := a.out.(*reelTap).out.(*testBox)
	otherBox := b.out.(*reelTap).out.(*testBox)
	look := input{}
	s.drive(0.3, actor{a, steady(look)})
	var r *combat.Rocket
	pressed, made, gone, opened, seen := -1, -1, -1, -1, -1
	var at [3]float64
	queued, otherQueued := len(box.entities), len(otherBox.entities)
	for i := range 90 {
		in := look
		if i < 3 {
			in.buttons = 0x10
		}
		s.drive(0.016, actor{a, steady(in)})
		if i == 0 {
			pressed = s.a.tick
		}
		for _, x := range s.a.m.combat.Rockets() {
			if r == nil && x.Shooter != nil && x.Shooter.Body() == a.Body() && x.Leaves.Definition == guidname.EntityField {
				r, made = x, s.a.tick
			}
		}
		if r != nil && gone < 0 && !slices.Contains(s.a.m.combat.Rockets(), r) {
			gone, at = s.a.tick, [3]float64(r.Position)
		}
		for _, u := range box.entities[queued:] {
			if opened < 0 && u.Op == world.OpCreate && u.Entity >= projectiles.FieldFirst && u.Entity < projectiles.FieldFirst+projectiles.FieldSpan {
				opened = s.a.tick
			}
		}
		for _, u := range otherBox.entities[otherQueued:] {
			if seen < 0 && u.Op == world.OpCreate && u.Entity >= projectiles.FieldFirst && u.Entity < projectiles.FieldFirst+projectiles.FieldSpan {
				seen = s.a.tick
			}
		}
		queued, otherQueued = len(box.entities), len(otherBox.entities)
	}
	t.Logf("pressed %d, canister made %d, met the floor %d at %v, field created %d (owner), %d (other)", pressed, made, gone, at, opened, seen)
	if r == nil || gone < 0 || opened < 0 || seen < 0 {
		t.Fatal("no canister, it never landed, or no field")
	}
	if opened != gone {
		t.Fatalf("the canister met the floor in tick %d, the field was created in tick %d, want the same tick", gone, opened)
	}
	if seen != gone {
		t.Fatalf("the canister met the floor in tick %d, the other client's field was created in tick %d, want the same tick", gone, seen)
	}
}
