// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: a shot of a body the player drives named their parked own body. Echo duplicates Tracer (0x19EB) and, driving the copy,
// throws its Pulse Bomb (0x0034 n1, entity 0x0045): the copy's script ran the volley (combat.Command takes the driven script's
// shots), but the shot took Echo's own body and script, so its record went in her own body's ch2, where her client finds no such
// volley instance, and the lease ids were her own body's grants, which the copy's component 90 was never sent. The throw was never
// drawn or confirmed. A driven body's shot is that body's (projectiles.Steerer), and with no lease sent for it, a Local copy.
func TestAShotOfTheBodyThePlayerDrivesIsThatBodysShot(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var echo uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Echo" {
			echo = h.GUID
		}
	}
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", echo, 0}, sceneHero{"Bravo", guidname.HeroTracer, 1})
	s.acked = map[*Player]int{}
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{e, steady(input{})})
	for i := 0; i < 200 && a.driven() == nil; i++ {
		in := input{}
		if i == 0 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
	}
	d := a.driven()
	if d == nil {
		t.Fatal("Echo never drove the copy")
	}
	s.drive(2, actor{a, steady(input{})}, actor{e, steady(input{})}) // the copy's ultimate waits out its arrival
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.1, actor{a, steady(input{buttons: btnUltimate})}, actor{e, steady(input{})})
	for i := 0; i < 30; i++ {
		s.drive(0.016, actor{a, steady(input{})}, actor{e, steady(input{})})
		for _, sh := range s.a.m.combat.Projectiles().Shots() {
			if sh.Definition&0xFFFF != 0x0045 || sh.Server {
				continue
			}
			if sh.Body != d.pet.ID || sh.Script != d.script {
				t.Fatalf("the copy's Pulse Bomb is a shot of %08X (own body %08X, copy %08X)", sh.Body, a.body, d.pet.ID)
			}
			if !sh.Local {
				t.Fatal("the copy's Pulse Bomb waits for a confirm of a lease the copy was never sent")
			}
			return
		}
	}
	t.Fatal("the copy threw no Pulse Bomb")
}
