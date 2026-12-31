// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/bots"
)

// Catches: the free flight (STUStatescriptStateFlight) as a hand rule that flew the body along its aim and ignored the movement input. The
// client's modifier accelerates toward the desired direction on a frame turned to the aim, with the sideways input
// times the state's m_strafeScale: Echo's Flight (0x1BB6 n29, 1) strafes with the side key, D.Va's Boosters (0x47E n58, 0) do not.
// Each hero presses the ability with the side key held for 1.5 s; the sideways distance flown is checked.
func TestAFreeFlightStrafesByItsStatesRate(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	for _, c := range []struct {
		name    string
		strafes bool
	}{{"Echo", true}, {"D.Va", false}} {
		var guid uint64
		for _, h := range deps.Spawnable.All() {
			if h.Name == c.name {
				guid = h.GUID
			}
		}
		s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
		p := s.a.join(1, "A", 0)
		s.order = append(s.order, p)
		s.a.spawn(p)
		s.a.pick(p, guid)
		drive := ackedDrive(s, p)
		drive(1, nil)
		mv := p.mover
		if d := p.driven(); d != nil && d.mover != nil {
			mv = d.mover
		}
		start := mv.Position
		flew := false
		for i := range 94 { // 1.5 s
			in := input{side: 127, pitch: -2000}
			if i < 2 {
				in.buttons = 0x08 // the first ability (Shift)
			}
			drive(0.016, &in)
			if !flew && mv.Flying() { // measured from the flight's first tick: the ticks before it walk with the side key
				start, flew = mv.Position, true
			}
		}
		if !flew {
			t.Errorf("%s: the ability never started a free flight", c.name)
			continue
		}
		feet := mv.Position
		side := math.Hypot(feet[0]-start[0], 0) // yaw 0: the side axis is x
		t.Logf("%s: moved (%.2f, %.2f, %.2f) m, sideways %.2f m, speed %.2f m/s", c.name, feet[0]-start[0], feet[1]-start[1], feet[2]-start[2], side, math.Sqrt(mv.Velocity[0]*mv.Velocity[0]+mv.Velocity[1]*mv.Velocity[1]+mv.Velocity[2]*mv.Velocity[2]))
		if c.strafes && side < 1 {
			t.Errorf("%s: flew %.2f m sideways with the side key held, want the strafe of rate 1", c.name, side)
		}
		if !c.strafes && side > 0.05 {
			t.Errorf("%s: flew %.2f m sideways with the side key held, want none (rate 0)", c.name, side)
		}
	}
}

// Echo's glide (0x1DFC n18 -> n11: in the air with the jump held, the movement mod sets the terminal velocity to 4 m/s and adds
// 0.5 to the speed scalar): holding jump from a jump, the fall settles at 4 m/s; a hero without it (Soldier: 76) falls on.
func TestEchosGlideHoldsTheFallToItsTerminalVelocity(t *testing.T) {
	t.Parallel()
	deps := testDeps(t)
	game := practice([2]int{1, 0})
	library := floorLibrary(t, game)
	for _, c := range []struct {
		name  string
		glide bool
	}{{"Echo", true}, {"Soldier: 76", false}} {
		var guid uint64
		for _, h := range deps.Spawnable.All() {
			if h.Name == c.name {
				guid = h.GUID
			}
		}
		s := &scene{t: t, a: newBenchWith(t, game, func(d *Deps) { d.Bots, d.Collision = &bots.Table{}, library }), frames: map[*Player]uint32{}}
		p := s.a.join(1, "A", 0)
		s.order = append(s.order, p)
		s.a.spawn(p)
		s.a.pick(p, guid)
		drive := ackedDrive(s, p)
		drive(1, nil)
		p.mover.Relocate([3]float64{p.mover.Position[0], p.mover.Position[1] + 30, p.mover.Position[2]}) // high up: a long fall
		low := 0.0
		for range 188 { // 3 s with jump held
			drive(0.016, &input{buttons: 0x40})
			low = math.Min(low, p.mover.Velocity[1])
		}
		vy := p.mover.Velocity[1]
		t.Logf("%s: vertical velocity after 3 s %.2f m/s (lowest %.2f)", c.name, vy, low)
		if c.glide && math.Abs(vy+4) > 0.2 {
			t.Errorf("%s: falls at %.2f m/s with jump held, want the glide's 4 m/s", c.name, -vy)
		}
		if !c.glide && low > -10 {
			t.Errorf("%s: fell at most %.2f m/s, want a free fall", c.name, -low)
		}
	}
}
