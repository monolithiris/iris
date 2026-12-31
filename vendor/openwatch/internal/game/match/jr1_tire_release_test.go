// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/correction"
	"openwatch/internal/game/entities"
)

// Catches: Junkrat kept in place after the RIP-Tire ends, by any of its ends: the armed tire's detonate buttons (0233 n20
// LogicalButton 20 primary, n21 37 ult, n62 29 secondary -> n39), its fuse, or its death (0233 n98, the 0x3E message). Each end
// destroys the tire (n128); 0232's possession switch n45 on "#38 is an entity" then ends the control state n48 and its view
// state n47, whose end names him again in component 44. Before the fix he then stood for as long as he had driven: the mod of the
// cast's n88 (speed 0, state s37, on while n6's anim holds #14597) began on the last frame his body stepped, and the first
// step after the release took the frames between for a frame jump and carried the mod's window forward (mover.Unstepped).
func TestJunkratWalksAgainAfterEveryEndOfTheRipTire(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		end  func(s *scene, tire *entities.Entity) (buttons int, ticks int)
	}{
		{"primary", func(*scene, *entities.Entity) (int, int) { return btnPrimary, 3 }},
		{"ultimate", func(*scene, *entities.Entity) (int, int) { return btnUltimate, 3 }},
		{"secondary", func(*scene, *entities.Entity) (int, int) { return 0x02, 3 }},
		{"fuse", func(*scene, *entities.Entity) (int, int) { return 0, 0 }},
		{"shot dead", func(s *scene, tire *entities.Entity) (int, int) {
			if v := s.a.m.combat.Vitals(tire.ID); v != nil {
				v.Damage(5000)
			}
			return 0, 0
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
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
			staleSlot, goneTicks := 0, 0
			var goneAt int
			tick := 0
			step := func(n int, in input) {
				for range n {
					s.drive(0.016, actor{a, steady(in)}, idle)
					tick++
					for _, e := range s.madeAll() {
						if uint32(e.Definition) == 0x039C {
							tire = e
						}
					}
					if tire != nil && tire.Gone() {
						if goneTicks == 0 {
							goneAt = tick
						}
						goneTicks++
						if slots := a.possessionSlots(); slots[0] == tire.ID || slots[1] == tire.ID {
							staleSlot++
						}
					}
				}
			}
			step(3, input{held: true, buttons: btnUltimate})
			step(125, input{held: true}) // past the 1.4 s + 0.2 s arm of 0233 n73, n25
			if tire == nil || a.driving == nil {
				t.Fatalf("Junkrat does not drive a tire 2 s after the cast (tire %v, driving %v)", tire, a.driving)
			}
			buttons, ticks := tc.end(s, tire)
			ended := tick
			step(ticks, input{held: true, buttons: buttons})
			for i := 0; i < 1500 && (tire == nil || !tire.Gone()); i++ {
				step(1, input{held: true})
			}
			if !tire.Gone() {
				t.Fatalf("the tire is still there 24 s after this end")
			}
			t.Logf("tire gone %d ticks after the end", goneAt-ended)
			step(5, input{held: true})
			if staleSlot > 1 {
				t.Errorf("component 44 named the gone tire for %d ticks (the state n48 ends on the tick after it goes at most)", staleSlot)
			}
			if a.driving != nil || a.held != (heldBodies{}) {
				t.Errorf("after the tire went: driving %v, held %+v; want his own controls", a.driving, a.held)
			}
			if slots := a.possessionSlots(); slots != [3]uint32{a.body, a.body, a.body} {
				t.Errorf("component 44 after the tire went: %08X, want his body %08X in all three", slots, a.body)
			}
			from := a.mover.Position
			step(125, input{held: true, forward: 127})
			if d := math.Hypot(a.mover.Position[0]-from[0], a.mover.Position[2]-from[2]); d < 8 {
				t.Errorf("he walked %.2f m in 2 s after the tire went, want about 10.5", d)
			}
		})
	}
}

// Catches: one move_mismatch on +0x24 at every end of a drive (live pw6 autotests 2026-12-06, Hanamura: f5199 on main and f4933 on
// the branch, the client's -1 against the server's 0x770 / 0x681, its pick stamp; f5613, 0x13C4 against 0x13C5). While the
// controls drive a pet the owner's client keeps its own body from the parked body's records (parkedBodyMovement), which it counts
// as corrections and predicts on from when the controls come back. Those records named the last input by the server's tick
// (movementOf, the other clients' record), or none when the body had no tick of input, where the server's own corrections
// (correction.Movement) name the mover's command frame: the first correction after the return then differed on +0x24.
func TestTheParkedBodysRecordNamesTheInputFrameItsCorrectionsDo(t *testing.T) {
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
	pick := int(a.queue.LastFrame()) - 10
	a.mover.SetInputFrame(pick) // the pick's stamp (switchHeroAt): no command with throttles since
	var tire *entities.Entity
	for tick := range 130 {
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
	if tire == nil || a.driving != tire {
		t.Fatalf("Junkrat does not drive a tire 2 s after the cast (tire %v, driving %v)", tire, a.driving)
	}
	a.mover.HasCorrected = false // this tick's record was sent: ask for it again
	u := s.a.m.parkedBodyMovement(a)
	if u == nil || u.Movement == nil || u.Movement.Frame == nil {
		t.Fatal("no record of the parked body while the tire is driven")
	}
	frame := *u.Movement.Frame
	want := correction.Movement(a.mover.Snapshot(frame)).InputFrame
	got := u.Movement.InputFrame
	if (got == nil) != (want == nil) || got != nil && *got != *want {
		t.Errorf("the parked body's record of frame %d names input frame %v, want %v as its corrections do (the mover's %d)", frame, deref(got), deref(want), pick)
	}
}

func deref(v *int) any {
	if v == nil {
		return "its own frame"
	}
	return *v
}

// Catches: Junkrat killed when the RIP-Tire he drives falls out of the map (live autotest 2026-12-06, Hanamura point A: the tire
// climbed the outer wall, fell past the barred height -8 at (-36.3, -8.8, -19.3), and the server's "out of bounds: probe dies"
// gave him "ULTIMATE SHUTDOWN / YOU HAVE DIED"). His own body stands where he cast it, so only the tire is out of bounds: it alone
// dies there, its death (0233's 0x3E message) ends the ride, and he drives himself again.
func TestJunkratLivesWhenHisTireFallsOutOfBounds(t *testing.T) {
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
	if h := s.a.m.barredHeight; h != -10 {
		t.Skipf("the Practice Range's barred height is %v, want -10", h)
	}
	var tire *entities.Entity
	step := func(n int, in input) {
		for range n {
			s.drive(0.016, actor{a, steady(in)}, idle)
			for _, e := range s.madeAll() {
				if uint32(e.Definition) == 0x039C {
					tire = e
				}
			}
		}
	}
	step(3, input{held: true, buttons: btnUltimate})
	step(125, input{held: true})
	if tire == nil || a.driving != tire {
		t.Fatalf("Junkrat does not drive a tire 2 s after the cast (tire %v, driving %v)", tire, a.driving)
	}
	at := tire.Mover().Position
	tire.Mover().Relocate([3]float64{at[0], -20, at[2]}) // under the barred height, his own body on the floor at y 1
	for i := 0; i < 200 && !tire.Gone(); i++ {
		step(1, input{held: true})
		if s.a.m.combat.IsDead(a) {
			t.Fatalf("Junkrat died when his tire went out of bounds (tick %d)", i)
		}
	}
	if !tire.Gone() {
		t.Fatal("the tire under the barred height is still there 3 s on")
	}
	step(5, input{held: true})
	if s.a.m.combat.IsDead(a) || a.driving != nil {
		t.Fatalf("after the tire went: dead %v, driving %v; want him alive on his own controls", s.a.m.combat.IsDead(a), a.driving)
	}
}

// Catches: D.Va surviving when the mech she drives falls out of the map. Her own body rides inside the mech, so it is out of
// bounds with it and the kill takes the player; killing only the driven pet (as the RIP-Tire's) would leave her alive under the map.
func TestDVaDiesWhenHerMechFallsOutOfBounds(t *testing.T) {
	t.Parallel()
	x := dkNew(t, "D.Va", "Reinhardt")
	if h := x.a.m.barredHeight; h != -10 {
		t.Skipf("the Practice Range's barred height is %v, want -10", h)
	}
	x.idle(1.5)
	mech := x.me.driven()
	if mech == nil {
		t.Fatal("D.Va drives no mech")
	}
	at := mech.mover.Position
	mech.mover.Relocate([3]float64{at[0], -20, at[2]}) // under the barred height
	for i := 0; i < 60 && !x.a.m.combat.IsDead(x.me); i++ {
		x.idle(0.016)
	}
	if !x.a.m.combat.IsDead(x.me) {
		t.Errorf("D.Va is alive 1 s after her mech went under the barred height (her body at y %.1f)", x.me.mover.Position[1])
	}
}
