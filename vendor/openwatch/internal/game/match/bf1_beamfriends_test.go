// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/entities"
)

// A beam held on someone on the shooter's side takes no health from him and none from what he or the shooter deployed, and
// still hurts the other side (Match.rayEntities: a ray whose filter names no relation goes through the caster's side). Every row is the real
// weapon's graph: its own key held for 2 s on the target.
type bf1Beam struct {
	hero    string
	buttons int
	hurts   bool // the weapon takes health from an enemy
}

var bf1Beams = []bf1Beam{
	{"Symmetra", btnPrimary, true},
	{"Zarya", btnPrimary, true},
	{"Echo", 0x10, true},
	{"Moira", btnSecondary, true},
	{"Winston", btnPrimary, true},
	{"Mercy", btnPrimary, false},
}

// bf1AllyHeroes are allies by body: a D.Va in her mech is a made body of hers.
var bf1AllyHeroes = []string{"tank", "D.Va"}

// bf1OnHero is what the beam took from a hero of the team, 6 m ahead.
func bf1OnHero(t *testing.T, b bf1Beam, team int, other string) float64 {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Beam", heroNamed(t, b.hero), 0}, sceneHero{"Other", heroNamed(t, other), team})
	a, o := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(o, a, [3]float64{0, 0, 6})
	s.drive(0.3, actor{a, steady(input{held: true})}, actor{o, steady(input{})})
	before := healthOf(s, o)
	s.drive(2, actor{a, steady(input{buttons: b.buttons, held: true})}, actor{o, steady(input{})})
	return before - healthOf(s, o)
}

// bf1Thing is a deployable: the hero that makes it, the key, whether the key stays held for it to stand.
type bf1Thing struct {
	name, hero string
	buttons    int
	held       bool
	confirm    bool // a primary press places it (a placement aim)
}

var bf1Things = []bf1Thing{
	{"Torbjorn turret", "Torbjörn", btnShift, false, false},
	{"Symmetra sentry", "Symmetra", btnShift, false, false},
	{"Reinhardt barrier", "Reinhardt", btnSecondary, true, false},
	{"Winston dome", "Winston", zBtnE, false, false},
	{"Orisa barrier", "Orisa", zBtnE, false, false},
	{"Mei wall", "Mei", zBtnE, false, true},
	{"Ashe dynamite", "Ashe", zBtnE, false, false},
	{"Junkrat trap", "Junkrat", zBtnE, false, false},
	{"Widowmaker mine", "Widowmaker", zBtnE, false, false},
}

// bf1OnThing is what the beam took from the deployable of a hero of the team: he makes it 6 m ahead of the beam and steps aside.
func bf1OnThing(t *testing.T, b bf1Beam, thing bf1Thing, team int) (lost float64, made bool) {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Beam", heroNamed(t, b.hero), 0}, sceneHero{"Maker", heroNamed(t, thing.hero), team})
	a, o := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(o, a, [3]float64{0, 0, 6})
	look := input{pitch: 4000, held: true}
	if thing.held { // a barrier held up faces the beam
		eye := a.mover.Position
		eye[1] += 1.6
		look.yaw, look.pitch, _ = toward(o, eye)
	}
	s.drive(0.3, actor{a, steady(input{held: true})}, actor{o, steady(look)})
	press := look
	press.buttons, press.held = thing.buttons, thing.held
	s.drive(0.05, actor{a, steady(input{held: true})}, actor{o, steady(press)})
	if thing.confirm {
		s.drive(0.3, actor{a, steady(input{held: true})}, actor{o, steady(look)})
		fire := look
		fire.buttons, fire.held = btnPrimary, false
		s.drive(0.05, actor{a, steady(input{held: true})}, actor{o, steady(fire)})
	}
	stay := look
	if thing.held {
		stay = press
	}
	s.drive(2.5, actor{a, steady(input{held: true})}, actor{o, steady(stay)})
	host := madeHost{s.a.m}
	var target *entities.Entity
	for _, m := range s.madeAll() {
		if v, ok := host.Health(m.ID); ok && !m.Gone() && !m.Died() && v[0]+v[1]+v[2] > 0 {
			target = m
		}
	}
	if target == nil {
		return 0, false
	}
	at := [3]float64{target.Position.X, target.Position.Y + 0.25, target.Position.Z}
	if thing.held {
		at[1] += 0.75
	} else {
		s.placeFrom(o, a, [3]float64{6, 0, 0})
	}
	yaw, pitch, _ := toward(a, at)
	sum := func() float64 {
		v, _ := host.Health(target.ID)
		return v[0] + v[1] + v[2]
	}
	before := sum()
	s.drive(2, actor{a, steady(input{buttons: b.buttons, yaw: yaw, pitch: pitch, held: true})}, actor{o, steady(stay)})
	return before - sum(), true
}

// bf1OnOwn is what the beam took from a deployable of the shooter's own.
func bf1OnOwn(t *testing.T, b bf1Beam, thing bf1Thing) (lost float64, made bool) {
	t.Helper()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Beam", heroNamed(t, b.hero), 0}, sceneHero{"Far", tankHero, 1})
	a, far := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(far, a, [3]float64{30, 0, 0})
	look := input{pitch: 4000, held: true}
	s.drive(0.3, actor{a, steady(look)}, actor{far, steady(input{})})
	press := look
	press.buttons, press.held = thing.buttons, thing.held
	s.drive(0.05, actor{a, steady(press)}, actor{far, steady(input{})})
	s.drive(2.5, actor{a, steady(look)}, actor{far, steady(input{})})
	host := madeHost{s.a.m}
	var target *entities.Entity
	for _, m := range s.madeAll() {
		if v, ok := host.Health(m.ID); ok && !m.Gone() && !m.Died() && v[0]+v[1]+v[2] > 0 {
			target = m
		}
	}
	if target == nil {
		return 0, false
	}
	yaw, pitch, _ := toward(a, [3]float64{target.Position.X, target.Position.Y + 0.25, target.Position.Z})
	sum := func() float64 {
		v, _ := host.Health(target.ID)
		return v[0] + v[1] + v[2]
	}
	before := sum()
	s.drive(2, actor{a, steady(input{buttons: b.buttons, yaw: yaw, pitch: pitch, held: true})}, actor{far, steady(input{})})
	return before - sum(), true
}

func TestNoBeamHurtsItsOwnDeployable(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		b     bf1Beam
		thing bf1Thing
	}{{bf1Beams[0], bf1Things[1]}, {bf1Beams[4], bf1Things[3]}} {
		t.Run(c.b.hero+"/"+c.thing.name, func(t *testing.T) {
			t.Parallel()
			lost, made := bf1OnOwn(t, c.b, c.thing)
			t.Logf("ROW %-10s own %-18s: made %v, lost %.1f", c.b.hero, c.thing.name, made, lost)
			if !made {
				t.Fatal("no deployable stands")
			}
			if lost > 0 {
				t.Errorf("her own lost %.1f", lost)
			}
		})
	}
}

func TestNoBeamHurtsAnAlly(t *testing.T) {
	t.Parallel()
	for _, b := range bf1Beams {
		t.Run(b.hero, func(t *testing.T) {
			t.Parallel()
			enemy := bf1OnHero(t, b, 1, "tank")
			for _, other := range bf1AllyHeroes {
				ally := bf1OnHero(t, b, 0, other)
				t.Logf("ROW %-10s hero: enemy lost %.1f, ally %s lost %.1f", b.hero, enemy, other, ally)
				if ally > 0 {
					t.Errorf("the ally %s lost %.1f", other, ally)
				}
			}
			if b.hurts && enemy <= 0 {
				t.Errorf("control: the enemy lost %.1f", enemy)
			}
			if !b.hurts && enemy > 0 {
				t.Errorf("the enemy lost %.1f to a beam that does not hurt", enemy)
			}
		})
	}
}

func TestNoBeamHurtsAFriendlyDeployable(t *testing.T) {
	t.Parallel()
	for _, b := range bf1Beams {
		for _, thing := range bf1Things {
			t.Run(b.hero+"/"+thing.name, func(t *testing.T) {
				t.Parallel()
				enemy, madeE := bf1OnThing(t, b, thing, 1)
				ally, madeA := bf1OnThing(t, b, thing, 0)
				t.Logf("ROW %-10s %-18s: made %v/%v, enemy's lost %.1f, ally's lost %.1f", b.hero, thing.name, madeE, madeA, enemy, ally)
				if !madeE || !madeA {
					t.Fatalf("no deployable stands (enemy's %v, ally's %v)", madeE, madeA)
				}
				if ally > 0 {
					t.Errorf("the ally's lost %.1f", ally)
				}
			})
		}
	}
}
