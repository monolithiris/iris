// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"openwatch/internal/game/entities"
	"testing"
)

// s116 (user reports: "Echo can't Duplicate D.Va", "Roadhog can't hook D.Va"): D.Va's pilot rides hidden from every viewer
// (0x26A n137 + n1) inside the mech her controls drive, at the mech's feet. She was a search candidate of her own and won the
// searches' tie (same axis, same angle) by her lower id, and the mech, which the client's searches for a player (kinds 0x40000)
// need, had no player kind in its word: Chain Hook's search (0x1C8 n17) took the pilot, its line of sight to her (n100 -> #2413)
// met the mech and the pull never began; Echo's Duplicate copied the pilot (0x40A), not the mech she copies in stock.

// s116Hook has Roadhog (the hooker) 10 m behind the victim's body on -z, facing it, and holds his hook for 1.3 s; it returns how
// far the body the victim's controls drive moved toward him.
func s116Hook(s *scene, hog, victim *Player) float64 {
	mv, _ := victim.steered()
	s.placeFrom(hog, victim, [3]float64{0, 0, -10})
	if hog.mover.Position[2] >= mv.Position[2] {
		s.t.Fatalf("Roadhog at %v is not behind the victim at %v", hog.mover.Position, mv.Position)
	}
	start := mv.Position
	s.drive(80*0.016, actor{hog, steady(input{buttons: btnShift})}, actor{victim, steady(input{})})
	end := mv.Position
	return math.Hypot(end[0]-start[0], end[2]-start[2])
}

// Catches: Chain Hook that takes D.Va's hidden pilot in place of the mech she drives (the pull never begins), or that does not
// take the pilot once the mech is gone.
func TestS116RoadhogHooksDVa(t *testing.T) {
	t.Parallel()
	t.Run("Mech", func(t *testing.T) {
		t.Parallel()
		s, dva, hog := mechVersus(t, tankHero)
		mech := dva.driven().pet
		if moved := s116Hook(s, hog, dva); moved < 5 {
			t.Fatalf("the hook moved D.Va's mech %08X %.3f m", mech.ID, moved)
		}
		if d := dva.driven(); d == nil || d.pet != mech {
			t.Error("D.Va left her mech during the hook")
		}
	})
	t.Run("Pilot", func(t *testing.T) {
		t.Parallel()
		s, dva, hog := mechVersus(t, tankHero)
		s.placeFrom(hog, dva, [3]float64{40, 0, 40}) // clear of the Self-Destruct's blast
		if _, err := s.a.m.FillUltimate(dva, 1); err != nil {
			t.Fatal(err)
		}
		s.drive(0.05, actor{dva, steady(input{buttons: btnUltimate})}, actor{hog, steady(input{})})
		s.drive(5, actor{dva, steady(input{})}, actor{hog, steady(input{})})
		if dva.driven() != nil {
			t.Fatal("D.Va still drives the mech 5 s after her Self-Destruct")
		}
		if s.a.m.combat.IsDead(dva) || s.a.m.combat.IsDead(hog) {
			t.Fatal("someone died in the Self-Destruct")
		}
		if s.a.m.inServedRoom(dva.team, dva.mover.Position) {
			// the pilot comes out where the mech stood, in her spawn room: its Phase Out (0xC8E n33) keeps her out of an enemy's search
			outOfSpawnRoom(dva)
			s.drive(0.3, actor{dva, steady(input{})}, actor{hog, steady(input{})})
		}
		if moved := s116Hook(s, hog, dva); moved < 5 {
			t.Fatalf("the hook moved D.Va's pilot %.3f m", moved)
		}
	})
}

// Catches: Echo's Duplicate that copies D.Va's hidden pilot (0x40A) while she drives the mech, or that does not take the mech at
// all; and, once the mech is gone, one that does not copy the pilot.
func TestS116EchoDuplicatesDVa(t *testing.T) {
	t.Parallel()
	t.Run("Mech", func(t *testing.T) {
		t.Parallel()
		x := s76New(t, "D.Va")
		fd := x.foe.driven()
		if fd == nil {
			t.Fatal("D.Va does not drive her mech")
		}
		if w := (madeHost{x.a.m}).BodyWord(fd.pet); w&PlayerKind == 0 {
			t.Errorf("the mech's word %#x has no player kind while she drives it", w)
		}
		if slots := echoPossessionOnWire(t, x.a.boxes[x.foe], x.foe.entity); slots[2] != uint64(x.foe.body) {
			t.Errorf("D.Va's primary body is %08X while she drives her mech, want pilot %08X", slots[2], x.foe.body)
		}
		s76Ult(x)
		d := x.me.driven()
		if d == nil {
			t.Fatalf("Echo drives no copy 1.6 s after her ultimate on D.Va's mech (charge %.0f)", ultCharge(x.me.bodyScript))
		}
		// the copy is the pawn's definition (0x19EB n4: STUConfigVarGetEntityDefinition of STUConfigVarGetPrimaryPossessedEntity, slot 2: the pilot), and Echo's controls go on
		// to the mech it spawns
		if pilot := x.foe.ownBodyGUID(); d.definition != pilot && d.definition != fd.definition {
			t.Errorf("Echo drives %X, neither D.Va's pilot %X nor her mech %X", d.definition, pilot, fd.definition)
		}
		for vi, v := range x.views {
			if e := v.Entity(d.pet.ID); e == nil || !e.Created {
				t.Errorf("client %d has no copy %08X", vi, d.pet.ID)
			}
		}
		// the copy's own 0x26A spawns its mech (n150 the copy's controller valid -> n172 -> n211 -> SpawnPet n7) and Echo drives it
		x.idle(1.5)
		d2 := x.me.driven()
		if d2 == nil || d2.definition != fd.definition {
			got := uint64(0)
			if d2 != nil {
				got = d2.definition
			}
			t.Fatalf("1.5 s into the Duplicate Echo drives %X, not a mech %X", got, fd.definition)
		}
		for vi, v := range x.views {
			if e := v.Entity(d2.pet.ID); e == nil || !e.Created {
				t.Errorf("client %d has no copy's mech %08X", vi, d2.pet.ID)
			}
		}
		if slots := echoPossessionOnWire(t, x.a.boxes[x.me], x.me.entity); slots[0] != uint64(d2.pet.ID) || slots[2] != uint64(d2.pet.Maker) {
			t.Errorf("Echo's client received slots %08X driving copied mech %08X, want copied pilot %08X as primary", slots, d2.pet.ID, d2.pet.Maker)
		}
	})
	t.Run("Pilot", func(t *testing.T) {
		t.Parallel()
		x := s76New(t, "D.Va")
		mech := x.foe.driven()
		if mech == nil {
			t.Fatal("D.Va does not drive her mech")
		}
		x.placeFrom(x.foe, x.me, [3]float64{0, 0, 30}) // the Self-Destruct's blast clear of Echo
		if _, err := x.a.m.FillUltimate(x.foe, 1); err != nil {
			t.Fatal(err)
		}
		x.drive(0.05, actor{x.foe, steady(input{buttons: btnUltimate})}, actor{x.me, steady(input{})}, actor{x.ally, steady(input{})})
		x.idle(5)
		if x.foe.driven() != nil {
			t.Fatal("D.Va still drives the mech 5 s after her Self-Destruct")
		}
		if w := (madeHost{x.a.m}).BodyWord(mech.pet); w&PlayerKind != 0 {
			t.Errorf("the released mech's word %#x keeps the player kind", w)
		}
		x.placeFrom(x.foe, x.me, [3]float64{0, 0, 10})
		x.idle(0.5)
		s76Ult(x)
		d := x.me.driven()
		if d == nil {
			t.Fatalf("Echo drives no copy 1.6 s after her ultimate on D.Va's pilot (charge %.0f)", ultCharge(x.me.bodyScript))
		}
		// the copy is the pilot's definition, and its 0x26A spawns its mech as the hero's own spawn does (n3 -> n118 #6868 unset ->
		// n149 -> n150 -> n172 -> n211 -> n7): per the data Echo drives a mech either way
		x.idle(1.5)
		if d = x.me.driven(); d == nil || d.definition != mech.definition || !s116MadeByCopyOf(x.a.m, d.pet, x.foe.ownBodyGUID()) {
			got := uint64(0)
			if d != nil {
				got = d.definition
			}
			t.Errorf("Echo drives %X, not the mech %X of a copy of D.Va's pilot %X", got, mech.definition, x.foe.ownBodyGUID())
		}
	})
}

// s116MadeByCopyOf reports whether a body pet was made by a body pet of the definition (Echo's copy of D.Va spawns its mech).
func s116MadeByCopyOf(m *Match, pet *entities.Entity, definition uint64) bool {
	maker := m.made.Get(pet.Maker)
	return maker != nil && maker.Definition == definition
}
