// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches (fx1c, e2e TDM directed_push): Brigitte's barrier pet 0x2284 is made at spawn (0x0EE3 n45 subgraph -> n161 -> n8) and
// lives on lowered; with rbp2's bone-turned hit rotation its shapes stopped Lucio's sight ray 0x...2D, so his sound wave never
// pushed her. Lowered (before any raise and after the release) it must meet no cast, raised it must (nodes.PoseCategoryOff:
// 0x0EE4 n33's category stack 0x...CA on only while raised). Fails without madeMeetsCasts.
func TestBrigittesLoweredBarrierMeetsNoCast(t *testing.T) {
	t.Parallel()
	const brigitte uint64 = guidname.HeroBrigitte
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Brigitte", brigitte, 1})
	a, b := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(b, a, [3]float64{0, 0, 3})
	check := func(what string, want bool) {
		t.Helper()
		found := false
		for _, e := range s.madeAll() {
			if e.Definition&0xFFFF == 0x2284 && !e.Gone() {
				found = true
				if got := madeMeetsCasts(e); got != want {
					t.Errorf("%s: Brigitte's barrier meets casts = %v, want %v", what, got, want)
				}
			}
		}
		if !found {
			t.Fatalf("%s: no barrier 0x2284", what)
		}
	}
	s.drive(1, actor{a, steady(input{})}, actor{b, steady(input{})})
	check("never raised", false)
	s.drive(0.6, actor{a, steady(input{})}, actor{b, steady(input{buttons: btnSecondary, held: true})})
	check("raised", true)
	s.drive(1, actor{a, steady(input{})}, actor{b, steady(input{})})
	check("lowered", false)
}

// Catches (issue #264): Brigitte's barrier gone for a whole life after a respawn. The new body's 0x0EE3 n8 (a Pet state that
// does not clobber) begins in the respawn's tick, while the old body's barrier still counted toward her limit, so none was
// made; the old one went only at the next sweep. Fails without petState.Release.
func TestBrigittesBarrierIsMadeAgainAfterARespawn(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = modelFloorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", tankHero, 0}, sceneHero{"Brigitte", guidname.HeroBrigitte, 1})
	a, b := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(b, a, [3]float64{0, 0, 5})
	barriers := func() int {
		n := 0
		for _, e := range s.madeAll() {
			if e.Definition&0xFFFF == 0x2284 && !e.Gone() && !e.Died() {
				n++
			}
		}
		return n
	}
	s.drive(1, actor{a, steady(input{})}, actor{b, steady(input{})})
	if barriers() != 1 {
		t.Fatalf("before the death: %d barriers, want 1", barriers())
	}
	s.a.m.combat.Kill(b, a)
	for i := 0; i < 1000 && s.a.m.combat.IsDead(b); i++ {
		s.drive(0.016, actor{a, steady(input{})}, actor{b, steady(input{})})
	}
	if s.a.m.combat.IsDead(b) {
		t.Fatal("Brigitte never respawned")
	}
	s.drive(1, actor{a, steady(input{})}, actor{b, steady(input{})})
	if got := barriers(); got != 1 {
		t.Errorf("after the respawn: %d barriers, want 1", got)
	}
}
