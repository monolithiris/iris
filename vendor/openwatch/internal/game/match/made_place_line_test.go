// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// Catches: the matrix log having nothing about where a pet is (sh1: Reinhardt's barrier drawn where it was raised while he
// walked on, invisible to the matrix and the DLL). The once-a-second place line of his walked barrier names him as its
// master, holds it near him, and the viewer's last record at its place (lag 0).
func TestTheMadePlaceLineHoldsReinhardtsBarrierAtHim(t *testing.T) {
	t.Parallel()
	s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) { d.Collision = floorLibrary(t, practice([2]int{1, 1})) },
		sceneHero{"Alpha", heroNamed(t, "Reinhardt"), 0}, sceneHero{"Bravo", tankHero, 1})
	a, foe := s.order[0], s.order[1]
	s.placeFrom(a, a, [3]float64{0, 0, 30})
	s.placeFrom(foe, a, [3]float64{10, 0, 0})
	s.drive(0.3, actor{a, steady(input{})}, actor{foe, steady(input{})})
	hold := input{buttons: btnSecondary, held: true}
	walk := hold
	walk.forward = 127
	for i := 0; i < 150; i++ { // raise it, then walk 1.5 s holding it
		in := hold
		if i >= 90 {
			in = walk
		}
		s.drive(0.016, actor{a, steady(in)}, actor{foe, steady(input{})})
		s.a.m.RemoteMovements(a)
	}
	for _, e := range s.madeAll() {
		if e.Definition&0xFFFF != 0x11A || e.Gone() {
			continue
		}
		p := s.a.m.madePlaceOf(a, standingTurn{sent: s.a.m.placed[a.slot].sent}, e)
		if p.Master == 0 || !p.Sent {
			t.Fatalf("barrier place line master=%d sent=%v, want a master (Reinhardt) and a record sent", p.Master, p.Sent)
		}
		// The barrier's record is held by Reinhardt (rb1: parent = him, key = bone 0x8C, place = the Attach's offset), so the
		// client places it from his pose; its local place cannot be compared with the server's world place.
		held := math.Hypot(p.At[0]-p.MasterAt[0], p.At[2]-p.MasterAt[2])
		if p.HeldBy != a.body || held > 3 {
			t.Fatalf("barrier at %v, last record %v held by %X, master %X at %v (held %.2f m): want the record held by Reinhardt %X and held under 3 m",
				p.At, p.Drawn, p.HeldBy, p.Master, p.MasterAt, held, a.body)
		}
		return
	}
	t.Fatal("no barrier 0x11A while Reinhardt holds it")
}
