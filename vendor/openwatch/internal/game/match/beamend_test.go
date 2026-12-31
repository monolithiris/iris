// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Catches: a lasting ModifyHealth with an update rate (Winston's beam FE n37, 0.1 s) that gives its first update one update
// after it begins and pays the part update at its end, so the first damage came 0.1 s after the press and each release of
// the beam was one more small hit and one more hit sound (0x1C7 n120) a few ticks after the last. The beam is held 15 to 22
// ticks on a body 5 m ahead, then let go: its first hit must come at the press, and its hits one update apart, none at the
// release.
func TestABeamsHitsComeAtItsUpdatesAndNoneAtItsRelease(t *testing.T) {
	t.Parallel()
	for held := 15; held <= 22; held++ {
		t.Run(fmt.Sprint(held), func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
				sceneHero{"Winston", heroNamed(t, "Winston"), 0}, sceneHero{"Target", tankHero, 1})
			a, o := s.order[0], s.order[1]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(o, a, [3]float64{0, 0, 5})
			s.drive(0.5, actor{a, steady(input{held: true})}, actor{o, steady(input{})})
			at := o.mover.Position
			at[1] += 1.2
			yaw, pitch, _ := toward(a, at)
			start := s.a.tick
			var hits []int
			next := a.bodyScript.Comp.Ran
			a.bodyScript.Comp.Ran = func(inst *runtime.Instance, node *graph.Node) {
				if next != nil {
					next(inst, node)
				}
				if inst.Graph.Index == 0x1C7 && node.Pos == 1 {
					hits = append(hits, s.a.tick-start)
				}
			}
			fire := func(i int) input {
				in := input{yaw: yaw, pitch: pitch, held: true}
				if i < held {
					in.buttons = btnPrimary
				}
				return in
			}
			s.drive(0.8, actor{a, fire}, actor{o, steady(input{})})
			if len(hits) < 2 || hits[0] > 1 {
				t.Fatalf("hits at ticks %v after the press, want the first at it and more at the updates", hits)
			}
			for i := 1; i < len(hits); i++ {
				if gap := hits[i] - hits[i-1]; gap < 5 {
					t.Errorf("hits at ticks %v: %d and %d are %d ticks apart, want an update (0.1 s)", hits, hits[i-1], hits[i], gap)
				}
			}
		})
	}
}
