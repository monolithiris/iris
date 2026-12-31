// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// ls1: Meteor Strike (graph 0xC51) lands among three enemies and damages every one of them. The graph walks its TrackTargets
// list itself: n2 #39 = 0 -> n4 (#39 < count(#375)) -> n5/n6 the falloff of #9326[#39] -> n7 ModifyHealth on #375[#39] ->
// n8 -> n3 #39 + 1 -> n4. A list read as its first entry (count 1, or every index giving entry 0) hits one target only.
func TestLs1MeteorStrikeHitsEveryTarget(t *testing.T) {
	t.Parallel()
	sizes := [2]int{1, 3}
	s := newSceneTuned(t, sizes, func(d *Deps) {
		d.Collision = floorLibrary(t, practice(sizes))
	}, sceneHero{"Alpha", heroNamed(t, "Doomfist"), 0}, sceneHero{"Bravo", tankHero, 1},
		sceneHero{"Charlie", tankHero, 1}, sceneHero{"Delta", tankHero, 1})
	a, foes := s.order[0], s.order[1:]
	s.acked = map[*Player]int{}
	idle := func() []actor {
		out := make([]actor, 0, len(foes))
		for _, f := range foes {
			out = append(out, actor{f, steady(input{})})
		}
		return out
	}
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	const dist = 6.0
	for i, off := range [][3]float64{{-1.5, 0, dist}, {1.5, 0, dist}, {0, 0, dist + 1.5}} {
		s.placeFrom(foes[i], a, off)
	}
	if _, err := s.a.m.FillUltimate(a, 1); err != nil {
		t.Fatalf("fill: %v", err)
	}
	s.drive(0.3, append([]actor{{a, steady(input{})}}, idle()...)...)
	before := make([]float64, len(foes))
	for i, f := range foes {
		before[i] = healthOf(s, f)
	}
	pitch := int(math.Round(math.Atan2(eyeHeight(a), dist) / (2 * math.Pi) * 65536))
	for i := 0; i < 63+250; i++ {
		in := input{held: true, pitch: pitch}
		if i < 3 {
			in.buttons = btnUltimate
		}
		if i >= 63 && i < 66 {
			in.buttons |= btnPrimary
		}
		s.drive(0.016, append([]actor{{a, steady(in)}}, idle()...)...)
	}
	if _, bs := a.steered(); bs != nil && bs.Comp != nil {
		for _, inst := range bs.Comp.Instances() {
			if inst.Graph.Index != 0xC51 {
				continue
			}
			for _, v := range inst.Vars() {
				if v.ID == 375 || v.ID == 39 || v.ID == 9326 || v.ID == 476 {
					t.Logf("var %d = %#v", v.ID, v.Base())
				}
			}
		}
	}
	hit := 0
	for i, f := range foes {
		lost := before[i] - healthOf(s, f)
		t.Logf("foe %d lost %.1f", i, lost)
		if lost > 0 {
			hit++
		}
	}
	if hit != len(foes) {
		t.Fatalf("Meteor Strike hit %d of %d enemies in its radius", hit, len(foes))
	}
}
