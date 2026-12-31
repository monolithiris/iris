// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Seismic Slam (graph 0xB27) has its own landing effect: n152's TrackTargets ends into the Shockwave n95 (effect 0x1DD9), whose
// begin plays n102 (0x1C9A). The clients of an enemy and an ally are told to play n102 once.
func TestSeismicSlamPlaysItsLandingEffect(t *testing.T) {
	t.Parallel()
	const (
		slam    = 0xB27
		impact  = 102
		slamBtn = 0x10
	)
	sizes := [2]int{2, 1}
	hero := heroNamed(t, "Doomfist")
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", hero, 0}, sceneHero{"Charlie", tankHero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, ally, foe := s.order[0], s.order[1], s.order[2]
	s.acked = map[*Player]int{}
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{5, 0, 20})
	s.placeFrom(ally, a, [3]float64{-5, 0, 20})
	idle := []actor{{ally, steady(input{})}, {foe, steady(input{})}}
	s.drive(0.3, append([]actor{{a, steady(input{})}}, idle...)...)

	g := s.a.m.deps.Graphs.Graph(slam)
	n := g.Node(impact)
	if n == nil || n.Class != "STUStatescriptActionEffect" {
		t.Fatalf("B27 n%d is not a Play effect", impact)
	}
	viewers, known := s.a.m.deps.Graphs.EffectViewers(data.GUID(n.Field("m_effect.m_effect")))
	t.Logf("n102 remote-synced %v, effect viewers %d (known %v)", slices.Contains(g.RemoteNodes, n), viewers, known)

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
		if inst.Graph.Index == slam {
			ran[node.Pos] = append(ran[node.Pos], s.a.tick)
		}
	}
	for i := range 150 {
		in := input{held: true}
		if i >= 1 && i < 4 {
			in.buttons = slamBtn
		}
		s.drive(0.016, append([]actor{{a, steady(in)}}, idle...)...)
	}
	t.Logf("n15 %v, n14 %v, n76 %v, n150 %v, n101 %v, n152 %v, n95 %v, n102 %v", ran[15], ran[14], ran[76], ran[150], ran[101], ran[152], ran[95], ran[impact])
	if len(ran[impact]) != 1 {
		t.Fatalf("the slam's landing effect n102 ran at %v, want once", ran[impact])
	}
	for name, view := range map[string]*remoteView{"enemy": foeView, "ally": allyView} {
		if got := view.ran[[2]int{slam, impact}]; len(got) != 1 {
			t.Errorf("the %s's client ran n102 at ticks %v, want once (chunks %d)", name, got, len(view.chunks))
		}
	}
}

// The slam stops 0.2 s after its landing's n98 (0xB27 n90's wait, then n96 StopAbility, n77, n78 #61 = #472), at a time inside a
// frame. A body put 12 m up as that frame begins, jumping (a press: an update at the frame's first ms), must not get the ring (n16 -> n160 -> n15 FindGround -> n14, the ring entity
// 0x1B69): the client's RayCast n17 sees the body's new place only at the frame's last ms (every change of its hit stamped 16F+15:
// 487 of 487, slamprobe 2026-12-03), after the stop wrote #61, so n16 (!#61) stays off. Casting at the frame's start, the
// server began the ring before the stop and sent its client 10 frames of it with the cooldown already shown (#316).
func TestSeismicSlamGivesNoRingInTheFrameItStops(t *testing.T) {
	t.Parallel()
	const slam = 0xB27
	sizes := [2]int{1, 1}
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", heroNamed(t, "Doomfist"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(foe, a, [3]float64{5, 0, 20})
	idle := []actor{{foe, steady(input{})}}
	s.drive(0.3, append([]actor{{a, steady(input{})}}, idle...)...)
	comp := a.bodyScript.Comp
	ran := map[int][]int{}
	stopFrame := -1
	next := comp.Ran
	comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
		if next != nil {
			next(inst, node)
		}
		if inst.Graph.Index != slam {
			return
		}
		ran[node.Pos] = append(ran[node.Pos], comp.Now)
		if node.Pos == 98 && stopFrame < 0 {
			stopFrame = (comp.Now + 200) / comp.FrameMS // n90's 0.2 s wait
		}
	}
	lifted := -1
	for i := range 200 {
		in := input{held: true}
		if i >= 1 && i < 4 {
			in.buttons = 0x10
		}
		if stopFrame >= 0 && lifted < 0 && comp.Frame+1 == stopFrame {
			at := a.mover.Position
			s.a.m.teleportOther(a.body, expr.Vec3{X: at[0], Y: at[1] + 12, Z: at[2]})
			lifted = stopFrame * comp.FrameMS
		}
		if lifted >= 0 && comp.Frame+1 < stopFrame+4 {
			in.buttons = 0x40 // a jump off the high place, as the player moves on after the slam
		}
		s.drive(0.016, append([]actor{{a, steady(in)}}, idle...)...)
	}
	if lifted < 0 || len(ran[78]) != 1 || ran[78][0]/comp.FrameMS != stopFrame {
		t.Fatalf("rig: lifted at %d ms, the cooldown write n78 at %v, want once in frame %d", lifted, ran[78], stopFrame)
	}
	for _, at := range ran[160] {
		if at >= lifted {
			t.Errorf("the ring began (n160 at %d ms) in the frame the slam stopped (n78 at %d ms): the ray saw the lift first", at, ran[78][0])
		}
	}
}
