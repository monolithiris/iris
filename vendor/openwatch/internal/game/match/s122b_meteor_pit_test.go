// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// s122b (s115 again, user: Doomfist dies to kill zones in Meteor Strike instead of being pushed to the zone's top). Catches: a
// change to what graph 0xC51 does when the top-down body is over a damage area. While the view is on, n109 (in n107's chase)
// asks STUConfigVarIsAboveKillVolume, the barred-way query, 50 m down from the body: over a damage area it is true, so n110 holds the
// floor #11069 at the body's height (the view rides the area's top) and n112 sets #11087 = 1. At the landing n115 reads #11087
// and takes the pit's branch: n114's movement change (the fall), not the impact on a floor. So landing over a damage area falls
// into it by the game's own data; nothing in the graph or the query lifts the body out. The per-map barred height (s122, the 002
// asset's +0x204: -12 on Lijiang) is far under the area here and the query's cast filter 0x1081 is the character one,
// so neither changes this.
func TestS122bMeteorOverADamageAreaLandsByThePitsFall(t *testing.T) {
	t.Parallel()
	const lijiang, control = guidname.MapLijiangTower, guidname.ModeControl
	probe := s115MapScene(t, lijiang, control, "Control", sceneHero{"Alpha", guidname.HeroDoomfist, 0}, sceneHero{"Bravo", tankHero, 1})
	ledges := s115Ledges(probe, 1)
	if len(ledges) == 0 {
		t.Fatal("no ledge beside a damage area on Lijiang")
	}
	l := ledges[0]
	s := s115MapScene(t, lijiang, control, "Control", sceneHero{"Alpha", guidname.HeroDoomfist, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	idle := actor{foe, steady(input{})}
	ran := map[int]bool{}
	next := a.bodyScript.Comp.Ran
	a.bodyScript.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if next != nil {
			next(inst, node)
		}
		if inst.Graph.Index == 0xC51 {
			ran[node.Pos] = true
		}
	}
	a.mover.Relocate(l.floor)
	s.drive(0.5, actor{a, steady(input{})}, idle)
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.drive(0.05, actor{a, steady(input{held: true, buttons: btnUltimate})}, idle)
	held := 0.0
	for i := 0; i < 200; i++ {
		in := input{held: true}
		if i > 40 && i < 100 {
			in = l.in
			in.held = true
		}
		if i >= 110 && i < 113 {
			in = input{held: true, buttons: btnPrimary}
		}
		if i == 109 {
			held = a.mover.Position[1]
		}
		s.drive(0.016, actor{a, steady(in)}, idle)
	}
	t.Logf("area top %.3f, held at %.3f before the landing, end %v", l.top, held, a.mover.Position)
	if !ran[112] || !ran[110] {
		t.Errorf("over the damage area n110/n112 (the query's true branch) did not run: %v/%v", ran[110], ran[112])
	}
	if !ran[114] {
		t.Error("the landing over the damage area did not take the pit's fall n114")
	}
}
