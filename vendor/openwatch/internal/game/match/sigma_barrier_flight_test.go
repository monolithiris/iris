// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// sigmaBarrierHeld is the distance (xz) of Sigma's Experimental Barrier pet 0x2D25 (graph 0x1B55 n6) to him, false when he
// has none.
func sigmaBarrierHeld(s *scene) (float64, bool) {
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF != 0x2D25 || e.Gone() {
			continue
		}
		at, ok := s.a.m.entityPlace(e.MasterEntity())
		if !ok {
			continue
		}
		return math.Hypot(float64(e.Position.X)-at[0], float64(e.Position.Z)-at[2]), true
	}
	return 0, false
}

// TestSigmasBarrierFliesWhileHeldAndStopsOnRelease: holding button 29 (secondary) throws the barrier: the owner's graph 0x1B55
// sets its state var 19777 to 2, the pet graph 0x1A2A n4 reads it (#40.id(19777) == 2) and turns its state 59 to 2, whose
// STUStatescriptStateScriptedFlight n22 ("Move in a direction", server-only: no client impl record) moves it along #40.id(2083) at 16.5 m/s; letting
// go sets 19777 to 3 and n26 stops it (state 3, the graph's own timing: 3 updates after the press it flies, the update of
// the release it stops). sh5: the pet stood at Sigma whatever he pressed (sh4 matrix "held=2.00"); the server took the
// class for an AI request only.
func TestSigmasBarrierFliesWhileHeldAndStopsOnRelease(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", heroNamed(t, "Sigma"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{30, 0, 0})
	s.drive(1, actor{a, steady(input{})}, actor{foe, steady(input{})})
	if held, ok := sigmaBarrierHeld(s); !ok || held > 3 {
		t.Fatalf("before the throw: barrier made %v, %.2f m from Sigma; want it made at him", ok, held)
	}
	tick := func(n int, in input) {
		for i := 0; i < n; i++ {
			s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})})
		}
	}
	tick(30, input{buttons: btnSecondary, held: true})
	flown, _ := sigmaBarrierHeld(s)
	if flown < 5 {
		t.Fatalf("0.48 s into the throw the barrier is %.2f m from Sigma, want it flown forward (16.5 m/s)", flown)
	}
	tick(5, input{})
	stopped, _ := sigmaBarrierHeld(s)
	tick(40, input{})
	later, _ := sigmaBarrierHeld(s)
	if math.Abs(later-stopped) > 0.01 || stopped < flown {
		t.Fatalf("after the release the barrier is at %.2f m then %.2f m from Sigma (%.2f m while held), want it stopped there",
			stopped, later, flown)
	}
}

// TestSigmasBarrierRedeploysAfterSelfRecall: throw, release, press again (recall: graph 0x1B55 brings the pet back to Sigma),
// then hold again after the recall's cooldown (#61, 2 s): the barrier must fly out a second time. The owner's switch
// 0x1B55 n158 (#9570 && !#61 && ...) re-reads its condition only when told #61 reached 0 (Ability.cool). User (live w153): "Sigma shield, once you deployed it and
// retracted it yourself, you can not redeploy it."
func TestSigmasBarrierRedeploysAfterSelfRecall(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", heroNamed(t, "Sigma"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{30, 0, 0})
	s.drive(1, actor{a, steady(input{})}, actor{foe, steady(input{})})
	tick := func(n int, in input) {
		for i := 0; i < n; i++ {
			s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})})
		}
	}
	tick(30, input{buttons: btnSecondary, held: true})
	tick(60, input{})
	out, _ := sigmaBarrierHeld(s)
	tick(30, input{buttons: btnSecondary, held: true})
	tick(150, input{})
	back, ok := sigmaBarrierHeld(s)
	t.Logf("thrown %.2f m, after recall %.2f m (made %v)", out, back, ok)
	if !ok || back > 3 {
		t.Fatalf("after the recall the barrier is %.2f m from Sigma (made %v), want it back on him", back, ok)
	}
	tick(30, input{buttons: btnSecondary, held: true})
	again, ok := sigmaBarrierHeld(s)
	if !ok || again < 5 {
		t.Fatalf("0.48 s into the second throw the barrier is %.2f m from Sigma (made %v), want it flown forward again", again, ok)
	}
}

// TestSigmasBarrierFliesWithoutAJump: the barrier's flight (0x1A2A n22 STUStatescriptStateScriptedFlight) moves it each
// update with no jump, so its break counter (world.Movement.Break) stays as it was. Raised each update, as a teleport's
// move raised it, every client started the barrier's place over at each record and drew it at whole server frames, with no
// blend between them: one frame 0.26 m, the next 0.53 m (user, live 2026-11-21: "shield when holding right click is laggy";
// remote_trace break 1, 2, 3 ... one a frame, the client's drawn steps whole multiples of the 0.264 m a frame).
func TestSigmasBarrierFliesWithoutAJump(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", heroNamed(t, "Sigma"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{30, 0, 0})
	s.drive(1, actor{a, steady(input{})}, actor{foe, steady(input{})})
	barrier := uint32(0)
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF == 0x2D25 && !e.Gone() {
			barrier = e.ID
		}
	}
	if barrier == 0 {
		t.Fatal("Sigma has no barrier")
	}
	before := s.a.m.madeBreaks[barrier]
	for i := 0; i < 30; i++ {
		s.drive(0.016, actor{a, steady(input{buttons: btnSecondary, held: true})}, actor{foe, steady(input{})})
	}
	flown, _ := sigmaBarrierHeld(s)
	if flown < 5 {
		t.Fatalf("0.48 s into the throw the barrier is %.2f m from Sigma, want it flown forward", flown)
	}
	if after := s.a.m.madeBreaks[barrier]; after != before {
		t.Fatalf("the barrier's break counter went from %d to %d in its flight, want it kept (no jump)", before, after)
	}
}
