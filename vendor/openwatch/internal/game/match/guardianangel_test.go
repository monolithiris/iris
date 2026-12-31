// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
)

// Catches: Mercy's Guardian Angel (0x6E) never flying on the server. n15 TrackTargets finds the ally (#536), n116 takes his
// velocity (STUConfigVarGetEntityVelocityVector of the ally) as the lead #681, n118 #682 = (#536 + #681) - owner(), n119 #680 = |#682|, and n110 needs
// 4 < #680 < 40 before n120 -> n3-n5 (destination) -> n1 StateMoveTo. With the ally's velocity and place unanswered #682 was 0
// (or minus Mercy's feet) and n1 never began. Mercy presses Shift aimed at an ally 10 m ahead; she must fly to him.
func TestGuardianAngelFliesMercyToTheAlly(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{2, 0})
	library := floorLibrary(t, game)
	s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
	p, q := s.a.join(1, "Mercy", 0), s.a.join(2, "Ally", 0)
	s.order = append(s.order, p, q)
	s.a.spawn(p)
	s.a.spawn(q)
	s.a.pick(p, heroGUID(t, deps, "Mercy"))
	s.a.pick(q, heroGUID(t, deps, "Soldier: 76"))
	drive := ackedDrive(s, p)
	drive(1, nil)
	mv := p.mover
	ally := q.mover
	ally.Relocate([3]float64{mv.Position[0], mv.Position[1], mv.Position[2] + 10})
	drive(0.1, nil)
	start := mv.Position
	gap := func() float64 {
		d := [3]float64{ally.Position[0] - mv.Position[0], ally.Position[1] - mv.Position[1], ally.Position[2] - mv.Position[2]}
		return math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
	}
	t.Logf("start gap %.2f m, mercy %v ally %v", gap(), mv.Position, ally.Position)
	best := gap()
	for i := range 60 { // ~1 s
		in := input{}
		if i < 2 {
			in.buttons = 0x08 // the first ability (Shift)
		}
		drive(0.016, &in)
		if g := gap(); g < best {
			best = g
		}
		if i%5 == 0 {
			t.Logf("tick %d gap %.2f pos %.3v v %.3v", i, gap(), mv.Position, mv.Velocity)
		}
	}
	t.Logf("moved %.2f m, closest gap %.2f m", math.Sqrt(sq(mv.Position[0]-start[0])+sq(mv.Position[2]-start[2])), best)
	if moved := mv.Position[2] - start[2]; moved < 6 {
		t.Errorf("Mercy flew %.2f m toward the ally, want the flight to his stand-off (n4: 10 - 3.7 m)", moved)
	}
	if best > 3 {
		t.Errorf("Mercy came no closer than %.2f m to the ally 10 m ahead: Guardian Angel did not fly", best)
	}
}
