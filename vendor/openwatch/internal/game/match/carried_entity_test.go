// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/projectiles"
	"openwatch/internal/game/world"
)

// Catches (user: "tracer pulse bomb appears twice"): Tracer's Pulse Bomb 0x0045 (model, projectile visual, graph 0x0C1B) drawn twice on every
// client. Its server entity was bound in the throw's records next to the copies: the thrower flew her predicted copy and the bound entity, the
// foe the record's copy and the bound entity, each two bombs of one definition. Each client must fly one, and the foe's must go with the release,
// which plays the blast (Projectiles.end).
func TestAPulseBombIsOneEntityOnEachClient(t *testing.T) {
	t.Parallel()
	const tracer uint64 = guidname.HeroTracer
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", tracer, 0}, sceneHero{"Bravo", tankHero, 1})
	s.acked = map[*Player]int{}
	a, foe := s.order[0], s.order[1]
	s.placeFrom(foe, a, [3]float64{6, 0, 0})
	view := newRemoteView(t, s.a, foe, a.body, tracer)
	s.a.onTick = func() { view.take(s.a.tick) }
	foe.seen.add(a.body, true) // the bench holds a watched body at its create frame
	a.bodyScript.SetUltCharge(a.bodyScript.UltCost())
	s.drive(1, actor{a, steady(input{})}, actor{foe, steady(input{})})
	if !s.a.m.combat.Observers().Has(foe, a.body) {
		t.Fatal("the foe's client does not watch Tracer")
	}
	from := map[*Player]int{a: len(s.a.boxes[a].entities), foe: len(s.a.boxes[foe].entities)}
	s.drive(0.1, actor{a, steady(input{buttons: zBtnUltimate})}, actor{foe, steady(input{})})
	var shot *projectiles.Shot
	ids := map[uint32]bool{} // every entity the bomb's server side or its shot names
	for range 250 {
		for _, r := range s.a.m.combat.Rockets() {
			if r.Definition != guidname.EntityPulseBomb {
				continue
			}
			if r.Entity != 0 {
				ids[r.Entity] = true
			}
			if r.Shot != nil {
				shot = r.Shot
			}
		}
		if shot != nil {
			for _, id := range slices.Concat(shot.SeenIDs, shot.BoundIDs) {
				ids[id[1]] = true
			}
			for _, id := range shot.Created {
				ids[id] = true
			}
		}
		s.drive(0.016, actor{a, steady(input{})}, actor{foe, steady(input{})})
	}
	if shot == nil || !shot.Ended {
		t.Fatalf("no thrown Pulse Bomb whose shot ended: %+v", shot)
	}
	for _, c := range []struct {
		name string
		p    *Player
	}{{"thrower", a}, {"foe", foe}} {
		created := map[uint32]bool{}
		released := false
		for _, u := range s.a.boxes[c.p].entities[from[c.p]:] {
			if !ids[u.Entity] {
				continue
			}
			switch u.Op {
			case world.OpCreate:
				created[u.Entity] = true
			case world.OpDestroy:
				released = released || u.Ch2 != nil
			}
		}
		if len(created) != 1 {
			t.Errorf("the %s's client was given %d entities of the bomb, %v: want one", c.name, len(created), created)
		}
		if !released {
			t.Errorf("the %s's bomb went with no release: no blast", c.name)
		}
	}
}

// Catches: a client that had not got the thrower's body's statescript at the throw (no Observers.Has: it joined, or the ack of the first frame is on its
// way) gets no record naming the made entity (projectiles.showOthers), so its component 50 stays inert and the entity stands where the create put it: the
// user's Sonic Arrow "going off where it is shot" for that client. Its create waits for the stop and carries the stuck point.
func TestAClientWithNoRecordGetsTheCarriedEntityWhereItStops(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroNamed(t, "Hanzo"), 0}, sceneHero{"Bravo", tankHero, 1})
	s.acked = map[*Player]int{}
	a, foe := s.order[0], s.order[1]
	s.placeFrom(foe, a, [3]float64{6, 0, 0})
	look := input{pitch: 4000, held: true}
	s.drive(0.5, actor{a, steady(look)}, actor{foe, steady(input{})})
	if foe.Seen(a.body) && s.a.m.combat.Observers().Has(foe, a.body) {
		t.Fatal("the foe's client would get the record: this test needs one that does not")
	}
	var bomb uint32
	createdAt, stuckAt := -1, -1
	var createdPlace, stuck [3]float64
	for i := 0; i < 160 && stuckAt < 0; i++ {
		in := look
		if i < 3 {
			in.buttons = btnShift
		}
		if i >= 63 && i < 66 {
			in.buttons = btnPrimary
		}
		s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})})
		for _, r := range s.a.m.combat.Rockets() {
			if d := r.Definition & 0xFFFF; (d != 0x20D && d != 0x149) || r.Entity == 0 {
				continue
			}
			bomb = r.Entity
			if r.Stuck {
				stuckAt, stuck = i, r.Position
			}
		}
		for _, u := range s.a.boxes[foe].entities {
			if bomb != 0 && u.Entity == bomb && u.Op == world.OpCreate && createdAt < 0 {
				createdAt = i
				if e := s.a.m.made.Get(bomb); e != nil {
					createdPlace = [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
				}
			}
		}
	}
	if stuckAt < 0 {
		t.Fatal("no stuck Sonic Arrow")
	}
	if createdAt >= 0 && createdAt < stuckAt-1 {
		t.Errorf("the foe's client got the entity's create at frame %d, %d frames before it stuck, at %v (stuck at %v)", createdAt, stuckAt-createdAt, createdPlace, stuck)
	}
	for i := 0; i < 5 && createdAt < 0; i++ {
		s.drive(0.016, actor{a, steady(look)}, actor{foe, steady(input{})})
		for _, u := range s.a.boxes[foe].entities {
			if u.Entity == bomb && u.Op == world.OpCreate {
				createdAt = stuckAt + 1 + i
				if e := s.a.m.made.Get(bomb); e != nil {
					createdPlace = [3]float64{e.Position.X, e.Position.Y, e.Position.Z}
				}
			}
		}
	}
	if createdAt < 0 {
		t.Fatal("the foe's client never got the entity's create")
	}
	if d := unitDist(createdPlace, stuck); d > 0.05 {
		t.Errorf("its create is at %v, %.2f m from where it stuck, %v", createdPlace, d, stuck)
	}
}
