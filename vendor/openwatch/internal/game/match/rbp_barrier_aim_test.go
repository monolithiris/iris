// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"openwatch/internal/game/aimsheet"
	"openwatch/internal/game/combat"
	"testing"

	"openwatch/internal/game/guidname"
)

// Catches: Reinhardt's Barrier Field blocking on the server as if he always looked level while the client draws it tilted with
// his aim (rb1/wt1/rp2 entxf: barrier pitch follows the aim pitch). The client holds the barrier 0x11A in his bone 0x8C's frame
// of his live pose; the bone turns with the aim sheet 0x94D of his set 0x44 (rows level / down 49.3 / up 90 / up 45 degrees,
// additive on the hold's pose). Looking level it stands in front of him and a shot at his chest from ahead meets it;
// looking straight up he holds it flat over his head and the same shot passes under it. Fails without the aimed bone pose (Models.NodeFrameAimed) and
// the held rotation of the hit shapes (entities.Entity.HitRotation). The packed cases hide the install: the sheets come from the
// graph data a pack carries (graphmap.AimSheets, graph.Store.AimSheet), as on a server run with --pack (rbp3); they fail without them.
func TestReinhardtsBarrierTiltsWithHisAimForShots(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		pitch  int
		meets  bool
		packed bool
	}{{"level", 0, true, false}, {"up", -16000, false, false}, {"packed_level", 0, true, true}, {"packed_up", -16000, false, true}} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := newSceneTuned(t, [2]int{1, 1}, func(d *Deps) {
				d.Collision = modelFloorLibrary(t, practice([2]int{1, 1}))
				d.AimSheets = aimsheet.New(d.Collision.GameRoot, d.Graphs)
				if c.packed {
					d.AimSheets = aimsheet.New(nil, d.Graphs)
				}
				d.AimSheets.Block = true
			},
				sceneHero{"Alpha", heroNamed(t, "Reinhardt"), 0}, sceneHero{"Bravo", tankHero, 1})
			a, foe := s.order[0], s.order[1]
			s.placeFrom(a, a, [3]float64{0, 0, 30})
			s.placeFrom(foe, a, [3]float64{10, 0, 0})
			s.drive(0.3, actor{a, steady(input{})}, actor{foe, steady(input{})})
			hold := input{buttons: btnSecondary, held: true, pitch: c.pitch}
			for i := 0; i < 60; i++ {
				s.drive(0.016, actor{a, steady(hold)}, actor{foe, steady(input{})})
			}
			var barrier uint32
			for _, e := range s.madeAll() {
				if e.Definition&0xFFFF == 0x11A && !e.Gone() {
					barrier = e.ID
				}
			}
			if barrier == 0 {
				t.Fatal("no barrier 0x11A 1 s after Reinhardt raised it")
			}
			m := s.a.m
			from, _ := searchWorld{m}.Facts(foe.body)
			const shot = guidname.FilterDefaultShot
			feet := a.mover.Position
			me, _ := searchWorld{m}.Facts(a.body)
			yaw := me.Yaw * 2 * math.Pi / 65536
			fwd := [3]float64{math.Sin(yaw), 0, math.Cos(yaw)}
			origin := [3]float64{feet[0] + 8*fwd[0], feet[1] + 1.6, feet[2] + 8*fwd[2]}
			_, tri, met := m.madeHit(origin, [3]float64{-fwd[0], 0, -fwd[2]}, 8, m.deps.castCategory(shot), shot, from, func(uint32) bool { return false })
			if got := met && tri.Object == barrier; got != c.meets {
				t.Fatalf("pitch %d: a shot at Reinhardt's chest from 8 m ahead meets his barrier = %v, want %v", c.pitch, got, c.meets)
			}
			// A stream of a radius meets its hit volumes, which tilt with it (combat.Target.Turn).
			streamMet := false
			for _, target := range (arena{m: m}).MadeTargets(shot, foe.body) {
				if target.Entity == barrier && target.HullGrown != nil {
					_, streamMet = target.HullGrown(combat.Vec(origin), combat.Vec{-fwd[0], 0, -fwd[2]}, 8, 0.5)
				}
			}
			if streamMet != c.meets {
				t.Fatalf("pitch %d: a stream at Reinhardt's chest from 8 m ahead meets his barrier = %v, want %v", c.pitch, streamMet, c.meets)
			}
		})
	}
}
