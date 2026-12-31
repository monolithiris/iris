// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/combat"
	"openwatch/internal/game/guidname"
	"openwatch/internal/vec"
)

// Catches: a raised barrier held at its holder's bone (Brigitte's 0x2284, Reinhardt's 0x11A) offered to a shot's cast as a free
// entity, rewound from its own kept places: a re-raised Brigitte barrier blended its last raise's place with its new one (0.70 m off
// after an 8 m walk). The client rewinds the holder in its place (combat.heldSeen), so the cast target must name the holder.
// Fails without madeHolder.
func TestARaisedBarrierIsHeldByItsHolderForShots(t *testing.T) {
	t.Parallel()
	for _, hero := range []string{"Brigitte", "Reinhardt"} {
		t.Run(hero, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
				sceneHero{"Soldier", guidname.HeroSoldier76, 0}, sceneHero{hero, heroNamed(t, hero), 1})
			so, b := s.order[0], s.order[1]
			s.placeFrom(so, so, [3]float64{0, 0, 30})
			s.placeFrom(b, so, [3]float64{0, 0, 8})
			raise := input{yaw: hk20Yaw(b, so), buttons: btnSecondary, held: true}
			s.drive(1.5, actor{so, steady(input{yaw: hk20Yaw(so, b)})}, actor{b, steady(raise)})
			targets := (arena{m: s.a.m}).MadeTargets(guidname.FilterDefaultShot, so.body)
			if len(targets) != 1 {
				t.Fatalf("%d cast targets with the barrier raised, want 1", len(targets))
			}
			if got := targets[0].Holder; got != b.body {
				t.Errorf("the raised barrier %X is held by %X, want %s's body %X", targets[0].Entity, got, hero, b.body)
			}
		})
	}
}

// Catches: a statescript cast run as a player's client saw it (madeHit, castHit under Match.seenAt) meeting a held barrier where its own
// kept places put it, while a hitscan shot meets it on its rewound holder (combat.heldSeen): the client's cast rewinds an attached
// entity through its root parent whichever cast asks. After a 0.25 s view delay of Brigitte walking
// and turning with her raised barrier, seenMade places and turns it where combat.HeldSeen does. Fails with seenMade's SeenShift for a
// held barrier: it kept the turn of now.
func TestACastMeetsAHeldBarrierOnItsRewoundHolder(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Soldier", guidname.HeroSoldier76, 0}, sceneHero{"Brigitte", heroNamed(t, "Brigitte"), 1})
	so, b := s.order[0], s.order[1]
	s.placeFrom(so, so, [3]float64{0, 0, 30})
	s.placeFrom(b, so, [3]float64{0, 0, 12})
	raise := input{yaw: hk20Yaw(b, so), buttons: btnSecondary, held: true}
	s.drive(1, actor{so, steady(input{yaw: hk20Yaw(so, b)})}, actor{b, steady(raise)})
	walk := func(i int) input { // walking and turning (an eighth of a turn a quarter second): the holder's move and turn both count
		in := raise
		in.forward, in.yaw = 127, raise.yaw+i*512
		return in
	}
	s.drive(0.5, actor{so, steady(input{yaw: hk20Yaw(so, b)})}, actor{b, walk})
	m := s.a.m
	targets := (arena{m: m}).MadeTargets(guidname.FilterDefaultShot, so.body)
	if len(targets) != 1 || targets[0].Holder != b.body {
		t.Fatalf("%d cast targets, want Brigitte's held barrier", len(targets))
	}
	e := m.made.Get(targets[0].Entity)
	body, ok := m.madeBody(e, e.HitRotation())
	if !ok {
		t.Fatal("the barrier has no shapes")
	}
	view := float64(m.tick) - 0.25/0.016
	m.seenAt = &seenView{tick: view, viewer: so}
	m.seenMade(&body, e)
	m.seenAt = nil
	want, held := m.combat.HeldSeen(so, targets[0], view)
	if !held {
		t.Fatal("combat keeps no places of the holder")
	}
	got := combat.Vec{float64(body.Translation[0]), float64(body.Translation[1]), float64(body.Translation[2])}
	if d := vec.Length(vec.Sub(got, want.Feet)); d > 1e-3 {
		t.Errorf("the cast's barrier at %v, %.3f m from where a shot meets it (%v)", got, d, want.Feet)
	}
	q := want.Turn
	if r := body.Rotation; math.Abs(float64(r[0])-q[0])+math.Abs(float64(r[1])-q[1])+math.Abs(float64(r[2])-q[2])+math.Abs(float64(r[3])-q[3]) > 1e-4 {
		t.Errorf("the cast's barrier turned %v, a shot's %v", r, q)
	}
}
