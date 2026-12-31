// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
)

// s122 (live 2026-11-08 21:46, Practice Range, frames 49582-49748 and 50290-50330: ~380 move_mismatch rows of 5-10 m). Catches:
// the top-down view of Meteor Strike (0xC51 n70, the client's mover class 13) letting the body down the Range's clip slope to its
// slab at y -19.83 while the client holds it at y -10.000. The class's step asks the query the way down, and the
// query bars every point under the map record's height (+0x114 of world +0x458), which the map's load copies from its 002 asset
// (+0x204: -10 on the Range); the server used the record constructor's -10000 for every map, so nothing was barred there.
func TestS122MeteorTopDownHeldAtTheRangesBarredHeight(t *testing.T) {
	t.Parallel()
	const rangeMap, rangeMode = guidname.MapPracticeRange, guidname.ModePracticeRange
	s := s115MapScene(t, rangeMap, rangeMode, "", sceneHero{"Alpha", guidname.HeroDoomfist, 0})
	if h := s.a.m.barredHeight; h != -10 {
		t.Fatalf("the Range's barred height is %v, want -10 (its 002 asset at +0x204)", h)
	}
	a := s.order[0]
	a.mover.Relocate([3]float64{30.7, 2.3, 8.9}) // the live strike's start: the floor at y 2.0 above the clip slope down to the slab at y -19.83
	s.drive(0.5, actor{a, steady(input{})})
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.05, actor{a, steady(input{held: true, buttons: btnUltimate})})
	low, top := math.Inf(1), false
	for i := 0; i < 160; i++ {
		in := input{held: true}
		if i > 40 {
			in = input{held: true, forward: -127, side: 127} // toward -x -z, the live strike's way (24.9, 4.5 at y -12.1 on the server)
		}
		s.drive(0.016, actor{a, steady(in)})
		if a.mover.TopDown() {
			top = true
			low = math.Min(low, a.mover.Position[1])
		}
	}
	t.Logf("top-down %v, lowest y %.4f, end %v", top, low, a.mover.Position)
	if !top {
		t.Fatal("Meteor Strike's top-down view never came on")
	}
	// On the tick the slope passes -10 the body dips under it once before the floor holds it (the query's cast meets the slope
	// until then; 's 0x1081 is the character include, which the slope's mask passes): the client does the same, live
	// 49581 at y -10.164 on both sides with no mismatch row, then -10.000. The end, held at -10 over the slab, is the client's.
	if y := a.mover.Position[1]; math.Abs(y+10) > 0.01 {
		t.Errorf("the top-down body ends at y %.4f over the Range's slab, want it held at -10 (the client's -10.000; the server had -19.83)", y)
	}
	if low < -11 {
		t.Errorf("the top-down body went down to y %.4f, more than a tick's dip under the Range's barred height -10", low)
	}
}
