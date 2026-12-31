// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: Meteor Strike's HUD timer staying on after the landing. The fire press takes n31's transition: n22 writes #215 = 0
// while the chase n31 still binds #215, then n31's abort runs ahead of the chase's let-go timer. The client's write handler
// marks the chase let go at once, so the end unbinds with no bake and
// #215 stays 0. With a bake #215 kept the countdown, and the timer presenter n176 (ceil(#215), #215 / #567) stayed on screen.
func TestDoomfistsMeteorStrikeFireClearsItsCountdown(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) {
		d.Collision = floorLibrary(t, practice(sizes))
	}, sceneHero{"Alpha", heroNamed(t, "Doomfist"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{0, 0, 6})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.3, actor{a, steady(input{})}, actor{foe, steady(input{})})
	countdown := func() (value float64, aiming bool) {
		for _, inst := range a.bodyScript.Comp.Instances() {
			if inst.Graph == nil || inst.Graph.Index != 0xC51 {
				continue
			}
			for _, st := range inst.States() {
				aiming = aiming || st.Active && st.Node.Pos == 31
			}
			for _, v := range inst.Vars() {
				if v.ID == 215 {
					value = expr.Float(v.Value())
				}
			}
		}
		return value, aiming
	}
	pitch := int(math.Round(math.Atan2(eyeHeight(a), 6) / (2 * math.Pi) * 65536))
	aimed := false
	for i := 0; i < 63+120; i++ {
		in := input{held: true, pitch: pitch}
		if i < 3 {
			in.buttons = btnUltimate
		}
		if i >= 63 && i < 66 {
			in.buttons |= btnPrimary
		}
		s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})})
		if _, on := countdown(); on {
			aimed = true
		}
	}
	if !aimed {
		t.Fatal("Meteor Strike never began its aim n31: the scene does not reach the press under test")
	}
	if left, on := countdown(); on || left != 0 {
		t.Fatalf("after the fire press #215 = %v (aim n31 on: %v), want 0: the countdown HUD n176 stays on", left, on)
	}
}

// Doomfist's Meteor Strike runs the Set Invisible states 0x0C51 n21 (s12) and n32 (s19), both with m_firstPersonInvisible and m_thirdPersonInvisible set and no
// concealing state or control state anywhere in his graphs. m_firstPersonInvisible acts only through the client's hidden-from walk (its getter
// has no other caller; 's copy of it into 's frame is never read again), which the view-list pass runs on
// the local player's own bodies and which reads the states only with bit 8 or 9 of the word: bit 9 for the body's own client. So while
// either is on, the body word carries bit 9 (concealAllBit), and not before.
func TestDoomfistsMeteorStrikeHidesHisBodyFromEveryViewerWhileItsSetInvisibleIsOn(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	var doomfist uint64
	for _, h := range deps.Heroes.All() {
		if h.Name == "Doomfist" {
			doomfist = h.GUID
		}
	}
	if doomfist == 0 {
		t.Skip("no Doomfist in the data")
	}
	s := newSceneTuned(t, [2]int{1, 1}, nil, sceneHero{"Alpha", doomfist, 0}, sceneHero{"Bravo", tankHero, 1})
	a, e := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(e, a, [3]float64{0, 0, 10})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.2, actor{a, steady(input{})}, actor{e, steady(input{})})
	if a.concealBits() != 0 {
		t.Fatalf("Doomfist's word has concealment bits %#x before the ultimate", a.concealBits())
	}
	invisibleOn := func() bool {
		for _, st := range a.bodyScript.Comp.StatesOf(setInvisibleClass) {
			if st.Active && st.Inst.Graph.Index == 0x0C51 && (st.Node.Pos == 21 || st.Node.Pos == 32) {
				return true
			}
		}
		return false
	}
	seen, wrong := false, 0
	for i := 0; i < 600; i++ {
		in := input{}
		if i < 2 {
			in.buttons = btnUltimate
		}
		s.drive(0.016, actor{a, steady(in)}, actor{e, steady(input{})})
		on := invisibleOn()
		seen = seen || on
		if on != (a.concealBits()&concealAllBit != 0) {
			wrong++
		}
	}
	if !seen {
		t.Fatal("Meteor Strike never turned on 0x0C51 n21 or n32: the scene does not reach the states under test")
	}
	if wrong > 0 {
		t.Errorf("for %d ticks bit 9 of Doomfist's word disagreed with his Set Invisible n21/n32 being on", wrong)
	}
	if a.concealBits() != 0 && !invisibleOn() {
		t.Errorf("bit 9 stayed on after the states ended: %#x", a.concealBits())
	}
}
