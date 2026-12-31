// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
)

// Live 1103 (Boi): Mercy could change Guardian Angel's target mid-flight; stock locks it once cast. 0x6E: the ability
// (n41/n46) begins n121 -> n110 (#536 && 4 < #680 < 40) with n112 (TrackTargets n15 -> #536) as its subgraph; on true n120
// copies #536/#681/#680 and aborts n110 (its m_abortPlug), then n3-n5 set the destination #431 and n1 MoveTo flies. Mercy
// casts at ally A 15 m ahead, then turns to ally B 15 m to her right (once only turning, once pressing Shift again): she must
// still arrive at A.
func TestGuardianAngelKeepsItsTargetWhenMercyTurnsMidFlight(t *testing.T) {
	t.Parallel()
	for _, again := range []bool{false, true} {
		deps := testDeps(t)
		game := practice([2]int{3, 0})
		library := floorLibrary(t, game)
		s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
		p, a, b := s.a.join(1, "Mercy", 0), s.a.join(2, "A", 0), s.a.join(3, "B", 0)
		s.order = append(s.order, p, a, b)
		for _, q := range []*Player{p, a, b} {
			s.a.spawn(q)
		}
		s.a.pick(p, heroGUID(t, deps, "Mercy"))
		s.a.pick(a, heroGUID(t, deps, "Soldier: 76"))
		s.a.pick(b, heroGUID(t, deps, "Soldier: 76"))
		drive := ackedDrive(s, p)
		drive(1, nil)
		mv := p.mover
		a.mover.Relocate([3]float64{mv.Position[0], mv.Position[1], mv.Position[2] + 15})
		b.mover.Relocate([3]float64{mv.Position[0] + 15, mv.Position[1], mv.Position[2]})
		drive(0.1, nil)
		gap := func(q *Player) float64 {
			d := [3]float64{q.mover.Position[0] - mv.Position[0], q.mover.Position[1] - mv.Position[1], q.mover.Position[2] - mv.Position[2]}
			return math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
		}
		turned := 16384 // a quarter turn: facing +x, at B
		for i := range 90 {
			in := input{}
			switch {
			case i < 2:
				in.buttons = 0x08
			case i >= 8:
				in.yaw = turned
				if again && (i == 8 || i == 9) {
					in.buttons = 0x08
				}
			}
			drive(0.016, &in)
			if i%10 == 0 {
				t.Logf("again=%v tick %d gapA %.2f gapB %.2f pos %.3v", again, i, gap(a), gap(b), mv.Position)
			}
		}
		if ga, gb := gap(a), gap(b); ga > 5 || gb < ga {
			t.Errorf("again=%v: Mercy ended %.2f m from A (cast at) and %.2f m from B (turned to): the target changed mid-flight", again, ga, gb)
		}
	}
}
