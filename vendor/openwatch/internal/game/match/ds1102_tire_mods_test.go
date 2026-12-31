// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/entities"
)

// Catches: the RIP-Tire stopping and floating in its owner's client's prediction, corrected every frame of its life (live
// 2026-11-02 09:58, frames 23835-24293: the client's gravity scale 0 against 1.75, its velocity the server's last times
// 1 - 24/62.5). 0234's switches n48 and n51 test whether the owner holds #9572 and #9521, the movement a Workshop rule set on
// him (1D30, 1D2D), and only then multiply gravity (n49) and speed (n50) by them. The client's member of an entity
// answers a variable it holds and no ruleset value; the server answered the ruleset's 1, so it told the states on and the client
// ran them on its null.
func TestTheRipTireTakesNoMovementFromAVariableItsOwnerDoesNotHold(t *testing.T) {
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
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	s.placeFrom(foe, a, [3]float64{40, 0, -40})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	idle := actor{foe, steady(input{})}
	s.drive(0.3, actor{a, steady(input{})}, idle)
	var tire *entities.Entity
	for tick := range 150 {
		in := input{held: true}
		if tick < 3 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, idle)
		for _, e := range s.madeAll() {
			if uint32(e.Definition) == 0x039C {
				tire = e
			}
		}
	}
	if tire == nil || tire.Script() == nil || tire.Mover() == nil {
		t.Fatal("no tire 2.4 s after the cast")
	}
	for _, inst := range tire.Script().Comp.Instances() {
		if inst.Graph.Index != 0x234 {
			continue
		}
		for _, st := range inst.States() {
			if (st.Node.Pos == 49 || st.Node.Pos == 50) && st.Active {
				t.Errorf("0234 n%d is on: the owner holds no #9572 or #9521", st.Node.Pos)
			}
		}
	}
	if v := tire.Mover().Velocity; v[0]*v[0]+v[2]*v[2] < 11*11 {
		t.Errorf("the tire runs at %.2f, want its 12 m/s", v)
	}
}

// Catches: the owner's state of a body an Attach holds named no parent. The tire's 0233 n160 holds it on Junkrat (#40) with the kept
// place at (0, 0, 1.4); the client's ground phase writes the parent, and with a state of another parent it puts the body
// at the offset (0, 0, 0): frames 3321 on of session userint1102h, +0x360 A0000101 against 0 with the place 0 in his frame.
func TestTheOwnersStateOfAHeldTireNamesItsParent(t *testing.T) {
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
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	s.placeFrom(foe, a, [3]float64{40, 0, -40})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	idle := actor{foe, steady(input{})}
	s.drive(0.3, actor{a, steady(input{})}, idle)
	held, ended := 0, 0
	for tick := range 400 {
		in := input{held: true}
		if tick < 3 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, idle)
		d := a.driven()
		if d == nil {
			continue
		}
		if len(d.script.Comp.Instances()) == 0 {
			continue
		}
		if _, _, _, parent, ok := s.a.m.attachment(d.script.Comp); ok {
			if parent != a.body {
				t.Fatalf("the tire is held on %08X, want its master's body %08X", parent, a.body)
			}
			held++
			if held <= 2 {
				continue // the state came on after this tick's commands; the hold begins a frame later (the client's modifier acts from the frame after the state's begin)
			}
			h := d.mover.History()
			st := h[len(h)-1]
			if st.Parent != a.body || st.ParentSub != 0 {
				t.Fatalf("tick %d: the owner's state names parent %08X sub %d, want %08X sub 0", tick, st.Parent, st.ParentSub, a.body)
			}
			if st.Local[0] != 0 || st.Local[1] != 0 || st.Local[2] < 1.399 || st.Local[2] > 1.401 {
				t.Fatalf("tick %d: place in the frame %v, want (0, 0, 1.4)", tick, st.Local)
			}
		} else if held > 0 {
			// the client's modifier still acts in the frame of its state's end (holdAttached; live runs 113435 and 123656: its tire
			// held one frame past the server's), and no longer after it
			h := d.mover.History()
			st := h[len(h)-1]
			if ended++; ended == 1 {
				if st.Parent != a.body {
					t.Fatalf("tick %d: the state names %08X in the frame the Attach ended, want him as the client's", tick, st.Parent)
				}
				continue
			}
			if st.Parent == a.body {
				t.Fatalf("tick %d: the state still names him a frame after the Attach ended", tick)
			}
			break
		}
	}
	if held < 2 {
		t.Fatal("the tire was never held")
	}
	t.Logf("held for %d ticks", held)
}
