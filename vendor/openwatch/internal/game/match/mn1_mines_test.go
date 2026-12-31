// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/world"
)

// mn1 (user): "Wreckingball mines do not arm properly, they stay on the ground". Catches: an ult that makes one server mine per volley (3 of
// 15, never named in a record) and bare copies for the rest, which run no graph; a stop message without the surface's normal (param 0x411, the
// mine's #1207 SurfaceNormal, n57's float target); STUStatescriptStateSimpleMoveTo (n58) that does not move the mine.
func TestEveryMineIsItsOwnEntityAndFloats(t *testing.T) {
	t.Parallel()
	s, _ := deployRun(t, "Wrecking Ball", btnUltimate, false, true, 2)
	mines := s.madeOf(guidname.EntityMinefieldMine)
	if len(mines) != 15 {
		t.Fatalf("%d server mines, want 15 (6 + 8 + 1 of 0x1517)", len(mines))
	}
	shots := 0
	for _, sh := range s.a.m.combat.Projectiles().Shots() {
		if sh.Definition != guidname.EntityMinefieldMine {
			continue
		}
		shots++
		if seen := projectiles.ClientIDs(sh.SeenIDs); len(seen) != 1 || sh.Stands != seen[0][1] {
			t.Errorf("a mine's shot names %X and stands as %08X: want its own one entity", sh.SeenIDs, sh.Stands)
		}
	}
	if shots != 15 {
		t.Errorf("%d shots, want one per mine", shots)
	}
	for _, e := range mines {
		if e.Unshown() {
			t.Errorf("mine %08X is not shown", e.ID)
		}
		// the bench floor is 1.0, the volley's world offset 0.23 (m_offsetAlongCollisionNormal_Environment), the float 1 m along the normal (n57)
		if e.Position.Y < 2.1 || e.Position.Y > 2.35 {
			t.Errorf("mine %08X stands at height %.3f, want about 2.23 (1 m off where it stuck)", e.ID, e.Position.Y)
		}
	}
	box := s.a.boxes[s.order[0]]
	for _, u := range box.entities {
		if u.Op == world.OpCreate && u.Entity >= 0xA00C0000 && u.Entity < 0xA00D0000 {
			t.Errorf("a bare copy %08X was created: every mine is a made entity", u.Entity)
		}
	}
}

// mn1 (user): "They also do not show explosions". Catches: mines that run no graph (12 of 15) and so never see the enemy: every mine must take
// its own trigger (n52 -> n51 -> n50 -> n8 ModifyHealth 130), and only the mine that went is gone.
func TestAMineGoesOffOnAnEnemyAndOnlyThatMine(t *testing.T) {
	t.Parallel()
	var ball uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Wrecking Ball" {
			ball = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) }, sceneHero{"Alpha", ball, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.drive(0.3, actor{a, steady(input{held: true})}, actor{foe, steady(input{})})
	s.placeFrom(foe, a, [3]float64{0, 0, 60})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.2, actor{a, steady(input{held: true})}, actor{foe, steady(input{})})
	s.drive(0.05, actor{a, steady(input{held: true, buttons: btnUltimate})}, actor{foe, steady(input{})})
	s.drive(2.5, actor{a, steady(input{held: true})}, actor{foe, steady(input{})})
	mines := s.madeOf(guidname.EntityMinefieldMine)
	if len(mines) != 15 {
		t.Fatalf("%d mines after the ult, want 15", len(mines))
	}
	before := healthOf(s, foe)
	target := mines[len(mines)-1] // a mine that is no volley's first: it had no graph before
	here, _ := a.steered()
	s.placeFrom(foe, a, [3]float64{target.Position.X - here.Position[0], 0, target.Position.Z - here.Position[2]})
	s.drive(0.6, actor{a, steady(input{held: true})}, actor{foe, steady(input{})})
	if lost := before - healthOf(s, foe); lost <= 0 {
		t.Errorf("the enemy on a mine lost nothing")
	}
	left := s.madeOf(guidname.EntityMinefieldMine)
	if slices.ContainsFunc(left, func(e *entities.Entity) bool { return e.ID == target.ID }) {
		t.Errorf("the mine that went off is still there")
	}
	if len(left) == 0 {
		t.Errorf("every mine went")
	}
}
