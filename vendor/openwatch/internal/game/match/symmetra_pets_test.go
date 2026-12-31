// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// turretsOf is every Sentry Turret (004:2658) that stands, oldest first.
func turretsOf(s *scene) []uint32 {
	var ids []uint32
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF == 0x2658 {
			ids = append(ids, e.ID)
		}
	}
	return ids
}

// Ported from main's TestSymmetraKeepsThreeTurretsAtMost (#80): a master keeps as many turrets as the turret's pet
// component allows (STUPetComponent m_maxNumPetsThisType = 3, entities.MostPets); a fourth throw takes the oldest away. The graphs
// do not count them (the ability holds three charges alone), so without the engine's limit a fourth turret stands.
func TestSymmetraKeepsThreeTurretsAtMost(t *testing.T) {
	t.Parallel()
	var symmetra uint64
	for _, h := range testDeps(t).Heroes.All() {
		if h.Name == "Symmetra" {
			symmetra = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", symmetra, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 40})
	look := input{pitch: 4000, held: true}
	press := look
	press.buttons = btnShift
	throw := func(seconds float64) {
		s.drive(0.05, actor{a, steady(press)}, actor{foe, steady(input{})})
		s.drive(seconds, actor{a, steady(look)}, actor{foe, steady(input{})})
	}
	s.drive(0.3, actor{a, steady(look)}, actor{foe, steady(input{})})
	for range 3 {
		throw(1.2)
	}
	first := turretsOf(s)
	if len(first) != 3 {
		t.Fatalf("%d turrets after three throws, want 3", len(first))
	}
	s.drive(20, actor{a, steady(look)}, actor{foe, steady(input{})}) // a charge comes back
	throw(1.2)
	now := turretsOf(s)
	if len(now) != 3 {
		t.Fatalf("%d turrets after a fourth throw, want 3", len(now))
	}
	for _, id := range now {
		if id == first[0] {
			t.Fatalf("the oldest turret %08X stands; want it gone for the fourth", id)
		}
	}
}
