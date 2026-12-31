// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/roles"
)

// A body that falls into a crease of two 70-degree slopes stays in the air there and cannot move: stallJump hops it straight up
// after stallSteps commands, and not before, as in the user's clip (stalljump.go): about 2.4 m, back where it was after about
// 1.06 s. The next hop is the same.
// Through the hop the graphs keep the crease's flag of a surface that is not ground (0x80000, TrackMovement's IsOnSlippery):
// Pharah refuels in the air off such a surface (graph 0x25 n41), and the hop must not refuel her (user, 2026-11-23). Catches:
// the flag lost in the hop's air.
func TestStallJumpPopsABodyWedgedInTheAir(t *testing.T) {
	t.Parallel()
	const run, rise, half = 1.1, 3.0, 20.0
	world := collision.NewWorld([]collision.Triangle9{
		{-run, rise, -half, 0, 0, half, 0, 0, -half}, {-run, rise, -half, -run, rise, half, 0, 0, half},
		{0, 0, -half, run, rise, half, run, rise, -half}, {0, 0, -half, 0, 0, half, run, rise, half},
	}, nil, nil, "crease", nil)
	ms := mover.NewMovers(nil, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	mv := ms.New([3]float64{0, 2, 0}, 0, world, mover.DefaultData(), collision.Team0)
	m := &Match{deps: &Deps{Log: quiet{}}}
	p := &Player{name: "wedged"}
	frame := 0
	step := func() {
		frame++
		mv.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Subframe: commands.NoSubframe}, 0.016, frame)
		m.stallJump(p, mv, nil, frame)
	}
	// hop waits for the next hop and gives how high the body rose over where it hopped from, by the time it fell back
	hop := func() float64 {
		start := frame
		for frame < start+3*stallSteps && !mv.KnockPending() {
			step()
		}
		if !mv.KnockPending() {
			t.Fatalf("no hop %d frames after frame %d: at %v, in the air %v", 3*stallSteps, start, mv.Position, mv.Airborne())
		}
		from, top, at, back := mv.Position[1], mv.Position[1], mv.Position, 0
		for n := range stallSteps {
			step()
			top = max(top, mv.Position[1])
			if back == 0 && n > 0 && mv.Position[1] <= from+0.02 {
				back = n + 1
				if off := math.Hypot(mv.Position[0]-at[0], mv.Position[2]-at[2]); off > 0.05 || back < 62 || back > 70 {
					t.Fatalf("the hop came back after %d commands, %.3f m to the side: want 62 to 70 (1.06 s) and none", back, off)
				}
			}
			if mv.GraphFlags()&0x80000 == 0 {
				t.Fatalf("frame %d of the hop, %.2f m up: the flag of a surface that is not ground is off", frame, mv.Position[1]-from)
			}
		}
		return top - from
	}
	first := hop()
	if frame < stallSteps {
		t.Fatalf("hopped at frame %d, before a stall of %d commands", frame, stallSteps)
	}
	if first < 2.3 || first > 2.6 {
		t.Fatalf("the first hop rose %.3f m, want 2.3 to 2.6", first)
	}
	if second := hop(); math.Abs(second-first) > 0.05 {
		t.Fatalf("the second hop rose %.3f m, the first %.3f m: want the same", second, first)
	}
}

// A body that falls freely is never stalled.
func TestStallJumpLeavesAFallingBody(t *testing.T) {
	t.Parallel()
	ms := mover.NewMovers(nil, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	mv := ms.New([3]float64{0, 50, 0}, 0, collision.FlatWorld(0, 50), mover.DefaultData(), collision.Team0)
	m := &Match{deps: &Deps{Log: quiet{}}}
	p := &Player{name: "falling"}
	for frame := 1; frame <= 2*stallSteps; frame++ {
		mv.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Subframe: commands.NoSubframe}, 0.016, frame)
		m.stallJump(p, mv, nil, frame)
		if mv.KnockPending() {
			t.Fatalf("a falling body jumped at frame %d, at %v", frame, mv.Position)
		}
	}
}
