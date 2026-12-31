// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Catches: Meteor Strike landing without its impact (user, build int1102h). 0C51's n109 asks STUConfigVarIsAboveKillVolume in the ascent, and #11087
// is its answer: true is a pit, which n111 reads to skip the glide to the target (n87, n180, n9) and n116 to skip the impact n18
// (0x1C97). The server answered "ground below", true on all ground, so neither the glide nor the impact ran. On plain ground n18
// runs where n28 ends, and the clients of an enemy and an ally are told to play it (a client plays a remote body's effect only
// when an RM item names it: CODE).
func TestMeteorStrikeLandsWithItsImpactOnPlainGround(t *testing.T) {
	t.Parallel()
	const (
		meteor = 0xC51
		impact = 18
	)
	sizes := [2]int{2, 1}
	hero := heroNamed(t, "Doomfist")
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", hero, 0}, sceneHero{"Charlie", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, ally, foe := s.order[0], s.order[1], s.order[2]
	s.acked = map[*Player]int{}
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatal(err)
	}
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{5, 0, 20})
	s.placeFrom(ally, a, [3]float64{-5, 0, 20})
	idle := []actor{{ally, steady(input{})}, {foe, steady(input{})}}
	s.drive(0.3, append([]actor{{a, steady(input{})}}, idle...)...)

	g := s.a.m.deps.Graphs.Graph(meteor)
	n := g.Node(impact)
	if n == nil || n.Class != "STUStatescriptActionEffect" {
		t.Fatalf("0C51 n%d is not a Play effect", impact)
	}
	viewers, known := s.a.m.deps.Graphs.EffectViewers(data.GUID(n.Field("m_effect.m_effect")))
	t.Logf("impact effect viewers %d (known %v)", viewers, known)

	foeView := newRemoteView(t, s.a, foe, a.body, hero)
	allyView := newRemoteView(t, s.a, ally, a.body, hero)
	s.a.onTick = func() {
		foeView.take(s.a.tick)
		allyView.take(s.a.tick)
	}
	ran := map[int][]int{}
	next := a.bodyScript.Comp.Ran
	a.bodyScript.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if next != nil {
			next(inst, node)
		}
		if inst.Graph.Index == meteor {
			ran[node.Pos] = append(ran[node.Pos], s.a.tick)
		}
	}
	drive := func(ticks, buttons int) {
		for range ticks {
			s.drive(0.016, append([]actor{{a, steady(input{held: true, buttons: buttons})}}, idle...)...)
		}
	}
	drive(3, btnUltimate)
	drive(100, 0)
	if !a.mover.TopDown() {
		t.Fatal("no top-down view after the press")
	}
	high := a.mover.Position[1]
	drive(3, btnPrimary)
	drive(120, 0)
	if len(ran[28]) == 0 {
		t.Fatal("the descent n28 did not run")
	}
	t.Logf("n28 %v, n111 %v, n87 %v, n180 %v, n9 %v, n114 %v, n18 %v, n141 %v, n15 %v", ran[28], ran[111], ran[87], ran[180], ran[9],
		ran[114], ran[impact], ran[141], ran[15])
	t.Logf("high %.3f, now %.3f", high, a.mover.Position[1])
	if len(ran[114]) != 0 {
		t.Errorf("the pit's fall n114 ran at %v on plain ground", ran[114])
	}
	if len(ran[impact]) != 1 {
		t.Fatalf("the impact n18 ran at %v, want once", ran[impact])
	}
	if d := math.Abs(float64(ran[impact][0] - ran[28][0])); d < 30 {
		t.Errorf("n18 ran %v ticks after n28 began, n28 lasts #10680", d)
	}
	for name, view := range map[string]*remoteView{"enemy": foeView, "ally": allyView} {
		if got := view.ran[[2]int{meteor, impact}]; len(got) != 1 {
			t.Errorf("the %s's client ran the impact n18 at ticks %v, want once (chunks %d)", name, got, len(view.chunks))
		}
	}
}
