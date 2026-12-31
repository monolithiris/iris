// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/roles"
)

// climbWallMover is a body 0.6 m in front of a wall (its face at x = 2, facing -x), facing it, with a straight climb's
// controller (the climbing heroes' entry: up the wall, not held, not along it) on the wall in status 3 since this frame.
func climbWallMover(t *testing.T, frame int) *Mover {
	t.Helper()
	const wall, size = 2.0, 50.0
	world := collision.NewWorld([]collision.Triangle9{
		{-size, 0, -size, -size, 0, size, size, 0, size}, {-size, 0, -size, size, 0, size, size, 0, -size}, // the floor
		{wall, 0, -size, wall, size, size, wall, size, -size}, {wall, 0, -size, wall, 0, size, wall, size, size}, // the wall, facing -x
	}, nil, nil, "wall", nil)
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{wall - 0.6, 1, 0}, 16384, world, DefaultData(), 0x8) // facing +x
	m.HangWall([3]int{1, 1, 1}, m.ClimbConfigFrom(ClimbFields{
		WallAngle: 45, ReachNear: 0.8, ReachFar: 0.8, MinSpeed: 1, AwayAngle: 90, SearchGrounded: true, ReturnDist: 1000,
		Entries: []ClimbEntryFields{{ID: 0x4EA, Angle: 30, LaneY: 1, Direction: [3]float64{0, 1, 0}, NeedsInput: true,
			MinUpSpeed: 4.5, SlowTime: 0.2, Duration: 1, FadeAfter: 1.5, SlowAfter: 0.5, NoGate: true}},
	}))
	m.climbBegin(frame)
	m.climb.Status, m.climb.Normal, m.climb.Entry = climbStarting, [3]float64{-1, 0, 0}, 0x4EA
	m.Velocity = [3]float64{0.5, 4.5, 0}
	return m
}

// Catches: a body that lands with the jump button held and walks off an edge taken for one that fell, where the client's flags keep the
// take-off's latch until the button is up on the ground (flags&9 == 9, not 8).
func TestAWalkOffTheEdgeIsNoFallWhileTheJumpIsHeld(t *testing.T) {
	t.Parallel()
	for _, held := range []bool{true, false} {
		ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
		m := ms.New([3]float64{0, 1, 0}, 0, collision.FlatWorld(1, 6), DefaultData(), 0x8)
		frame := 0
		step := func(jump bool, forward int) {
			frame++
			c := commands.Command{Frame: uint32(frame), Subframe: commands.NoSubframe, Forward: forward}
			if jump {
				c.Buttons = commands.Jump
			}
			m.Step(c, 0.016, frame)
		}
		for range 10 {
			step(false, 0)
		}
		for range 120 {
			step(true, 0)
		}
		if m.Airborne() {
			t.Fatal("the jump did not land")
		}
		for i := 0; i < 200 && !m.Airborne(); i++ {
			step(held, 127)
		}
		if !m.Airborne() || m.Fell() == held {
			t.Errorf("walked off the edge with the jump held %v: in the air %v, fell %v (flags %X)", held, m.Airborne(), m.Fell(), m.flags)
		}
	}
}

// The client works out the wall's side for every entry (the
// block's byte +0x1D), not only for one that runs along the wall: a straight climb's block holds a side (run
// 20261115-061927-gw1_wallclimb frame 4074: the client's side 1 where the server had 0).
func TestAStraightClimbWorksOutTheWallsSide(t *testing.T) {
	t.Parallel()
	m := climbWallMover(t, 100)
	if !m.climbSearch(101, 0.016, 0, 1, [2]float64{1, 0}) {
		t.Fatal("the climb lost the wall it faces")
	}
	if m.climb.Side == 0 {
		t.Fatalf("a straight climb on the wall has no side: block %+v", m.climb)
	}
}

// The held term is true past the controller's first 0.3 s, with no entry, or for an entry that is
// not held, so a straight climb's first cast on the wall is the sphere at once, not after 0.3 s. With a ray
// the climb took the Practice Range wall's edge for its normal on its second tick there and lost the wall (run
// 20261115-061927-gw1_wallclimb frames 3721..3723).
func TestAStraightClimbsFirstCastIsTheSphereAtOnce(t *testing.T) {
	t.Parallel()
	m := climbWallMover(t, 100)
	e := m.Climb.entry(0x4EA)
	if rs := m.newRaySearch(101, m.Velocity, [3]float64{1, 0, 0}, false, true, e); !rs.firstSphere {
		t.Fatal("a straight climb's first cast on the wall in its first 0.3 s is a ray, want the sphere")
	}
	e.Held = true
	if rs := m.newRaySearch(101, m.Velocity, [3]float64{1, 0, 0}, false, true, e); rs.firstSphere {
		t.Fatal("a held entry's first cast in its first 0.3 s is the sphere, want a ray")
	}
}

// Statuses 3 and 4 put the body on the wall's ground with: a body that jumped or fell has
// those flags cleared and its air ticks (state +0x10) 0. MEASURED (run 20261115-062853, Genji's climb, frame 3788): the
// client's air ticks 0 on the first tick of status 4, the server's 8.
func TestTheClimbOnTheWallZeroesTheAirTicks(t *testing.T) {
	t.Parallel()
	m := climbWallMover(t, 100)
	m.flags |= fellFlag
	m.AirTicks = 8
	m.climbStartingPhase(101, 0.016, m.Climb.entry(0x4EA))
	if m.AirTicks != 0 || m.flags&(jumpedFlag|fellFlag) != 0 {
		t.Fatalf("after status 3's tick the air ticks are %d and the flags %#x, want 0 and no jump or fall", m.AirTicks, m.flags)
	}
}
