// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/decode"
)

// s120: Seismic Slam's wave (0B27 n95, s44) is an instant, non-ticked Shockwave (not an StEC class: a remote copy starts it only
// when a frame carries it on). It began and ended in one server frame, so no other client ever ran it, and its effect
// 0x1DD9 (the ground impact) never showed. It must go out on in exactly one frame.
func TestS120SlamWaveGoesOnToTheEnemysClient(t *testing.T) {
	t.Parallel()
	const slamBtn = 0x10
	sizes := [2]int{1, 1}
	hero := heroNamed(t, "Doomfist")
	s := newSceneTuned(t, sizes, func(d *Deps) { d.Collision = floorLibrary(t, practice(sizes)) },
		sceneHero{"Alpha", hero, 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.acked = map[*Player]int{}
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{5, 0, 20})
	idle := []actor{{foe, steady(input{})}}
	s.drive(0.3, append([]actor{{a, steady(input{})}}, idle...)...)
	view := newRemoteView(t, s.a, foe, a.body, hero)
	seen := map[int]int{}
	view.frame = func(tick int, f *decode.Frame) {
		for id, item := range f.Instances {
			if view.client.Instances[id] != 0xB27 {
				continue
			}
			for index, st := range item.States {
				if index == 44 && st.Active {
					seen[index]++
				}
				if index == 44 {
					t.Logf("tick %d s%d on %v payload %v", tick, index, st.Active, st.Payload)
				}
			}
		}
	}
	s.a.onTick = func() { view.take(s.a.tick) }
	for i := range 150 {
		in := input{held: true}
		if i >= 1 && i < 4 {
			in.buttons = slamBtn
		}
		s.drive(0.016, append([]actor{{a, steady(in)}}, idle...)...)
		for _, inst := range a.bodyScript.Comp.Instances() {
			if inst.Graph.Index == 0xB27 {
				if st := inst.State(44); st != nil && st.Counter > 0 && seen[-1] != st.Counter {
					seen[-1] = st.Counter
					t.Logf("tick %d server s44 counter %d on %v", s.a.tick, st.Counter, st.Active)
				}
			}
		}
	}
	if seen[44] != 1 {
		t.Errorf("the enemy's client was sent the wave state s44 (n95) on in %d frames, want 1: its Shockwave draws the wave's effect (0x1DD9) only from a state it sees begin", seen[44])
	}
}
