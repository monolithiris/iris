// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
)

// Send 0x5D1 in the Practice Range, outside a round change.
func comeBack(t *testing.T, s *scene, p *Player, others ...*Player) {
	t.Helper()
	old := p.body
	s.a.m.deliverFromMode(s.a.m.pawnOf(p), guidname.MessageComeBack, nil, GameModeEntity)
	idle := []actor{{p, steady(input{})}}
	for _, o := range others {
		idle = append(idle, actor{o, steady(input{})})
	}
	for i := 0; i < 10*62 && (!p.hasBody || p.body == old); i++ {
		s.drive(0.016, idle...)
	}
	if !p.hasBody || p.body == old {
		t.Fatalf("%s was not made again after 0x5D1 (body %08X, before %08X)", p.name, p.body, old)
	}
}

func TestDVaKeepsMechChargeWhenRecalledOutsideARoundChange(t *testing.T) {
	t.Parallel()
	s, a, _, before := dvaMechAt(t, 0.6)
	comeBack(t, s, a)
	for i := 0; i < 50 && a.driven() == nil; i++ {
		s.drive(0.1, actor{a, steady(input{})})
	}
	if a.driven() == nil {
		t.Fatal("no mech after the return to spawn")
	}
	s.drive(0.5, actor{a, steady(input{})}) // the mech sets its charge 0.1 s after its start (0x276 n132, n17)
	if after, _ := steeredCharge(t, a); after < before-1e-3 || after > before+heldGrowth {
		t.Errorf("the mech had %.1f, the new one starts at %.1f: want it kept", before, after)
	}
}

func TestEchoKeepsHerOwnChargeWhenRecalledOutsideARoundChange(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", heroNamed(t, "Echo"), 0}, sceneHero{"Bravo", heroNamed(t, "Ashe"), 1})
	s.acked = map[*Player]int{}
	a, e := s.order[0], s.order[1]
	echo := a.hero.GUID
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{e, steady(input{})})
	for i := 0; i < 120 && a.driven() == nil; i++ {
		in := input{}
		if i == 0 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
	}
	d := a.driven()
	if d == nil || d.script == nil {
		t.Fatal("Duplicate never gave Echo a copy to drive")
	}
	d.script.SetUltCharge(d.script.UltCost() * 0.9)
	a.bodyScript.SetUltCharge(a.bodyScript.UltCost() * 0.3)
	s.drive(0.1, actor{a, steady(input{})}, actor{e, steady(input{})})
	before := ultCharge(a.bodyScript)
	comeBack(t, s, a, e)
	s.drive(0.5, actor{a, steady(input{})}, actor{e, steady(input{})})
	if a.hero.GUID != echo || a.driven() != nil {
		t.Fatalf("after the return to spawn: hero %#x, driving a copy %v: want Echo on her own body", a.hero.GUID, a.driven() != nil)
	}
	if after := ultCharge(a.bodyScript); before <= 0 || after < before-1e-3 || after > before+heldGrowth {
		t.Errorf("Echo had %.1f of her own, after the return to spawn she has %.1f: want her own kept, not the copy's", before, after)
	}
}
