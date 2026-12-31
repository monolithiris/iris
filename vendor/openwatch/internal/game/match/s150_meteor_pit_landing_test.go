// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
)

// s150 (live 2026-11-08 match 65460959, Practice Range; user: Meteor Strike is safe while in the strike, a landing in a kill zone
// dies, and deaths come from the map's data, not from a fall distance). Catches: the last-resort fall rule (fellTooFar, 18 m, no
// data behind it; live "fell 21.8 m" on the Range's slab) coming back, and the barred height of the map record (the client's query
// ; -10 on the Range) not bounding the play space. While the top-down view is on, the body is held at -10 and lives; the
// landing over the barred space takes the graph's pit fall (0xC51 n115 -> n114) and dies under the height, before the slab at
// y -19.83. A plain walk off the same floor dies the same way, under the height, not on the slab after a distance.
func TestS150MeteorLandingOverTheRangePitDiesUnderTheBarredHeight(t *testing.T) {
	t.Parallel()
	const rangeMap, rangeMode = guidname.MapPracticeRange, guidname.ModePracticeRange
	s := s115MapScene(t, rangeMap, rangeMode, "", sceneHero{"Alpha", guidname.HeroDoomfist, 0})
	a := s.order[0]
	a.mover.Relocate([3]float64{30.7, 2.3, 8.9}) // the live strike's start (s122): the floor at y 2.0 above the clip slope to the slab
	s.drive(0.5, actor{a, steady(input{})})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.05, actor{a, steady(input{held: true, buttons: btnUltimate})})
	top, held, deadInView := false, 0.0, false
	for i := 0; i < 600 && !s.a.m.combat.IsDead(a); i++ {
		in := input{held: true}
		switch {
		case i > 40 && i < 160:
			in = input{held: true, forward: -127, side: 127} // toward -x -z over the slab, the live strike's way
		case i >= 170 && i < 173:
			in = input{held: true, buttons: btnPrimary} // land
		}
		s.drive(0.016, actor{a, steady(in)})
		if a.mover.TopDown() {
			top, held = true, a.mover.Position[1]
			deadInView = deadInView || s.a.m.combat.IsDead(a)
		}
	}
	end := a.mover.Position
	t.Logf("top-down %v, held at y %.3f, end %v, dead %v", top, held, end, s.a.m.combat.IsDead(a))
	if !top || math.Abs(held+10) > 0.5 {
		t.Fatalf("the top-down view did not hold the body at the Range's barred height -10 (top-down %v, held at %.3f)", top, held)
	}
	if deadInView {
		t.Error("the body died while the top-down view held it at the barred height")
	}
	if !s.a.m.combat.IsDead(a) {
		t.Fatalf("the landing over the Range's barred space lives (end %v)", end)
	}
	if end[1] < -12 {
		t.Errorf("the landing died at y %.2f, on the way to the slab rather than under the barred height -10", end[1])
	}

	p := s115MapScene(t, rangeMap, rangeMode, "", sceneHero{"Bravo", guidname.HeroDoomfist, 0})
	b := p.order[0]
	b.mover.Relocate([3]float64{30.7, 2.3, 8.9})
	p.drive(0.5, actor{b, steady(input{})})
	for i := 0; i < 900 && !p.a.m.combat.IsDead(b); i++ {
		p.drive(0.016, actor{b, steady(input{held: true, forward: -127, side: 127})})
	}
	t.Logf("plain walk: end %v, dead %v", b.mover.Position, p.a.m.combat.IsDead(b))
	if !p.a.m.combat.IsDead(b) {
		t.Fatalf("a plain walk off the floor into the Range's pit lives (end %v)", b.mover.Position)
	}
	if y := b.mover.Position[1]; y < -12 || y > -10 {
		t.Errorf("the plain fall died at y %.2f, want just under the barred height -10 (the middle of the body under it)", y)
	}
}
