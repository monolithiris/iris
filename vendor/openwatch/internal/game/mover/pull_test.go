// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/roles"
)

// A pull flies the body to its destination through the air, against no
// gravity and whatever the throttles say, lands on it and arrives (the status 4) the tick after, with its exit velocity (none
// here); without it the body walks.
func TestAPullFliesTheBodyToItsDestination(t *testing.T) {
	t.Parallel()
	m := testMover()
	dest := [3]float64{0, 2, 6}
	dir, way := PullDirection(m.Position, dest)
	key := [3]int{1, 2, 1}
	m.SetPull(&PullConfig{
		Destination: dest, Direction: dir, Top: PullTop(10, 0, way), Accel: 100, Lateral: 0.3, Progress: 1, Stuck: 0.3,
		CapFlat: 10000, CapUp: 10000, CapTotal: 0, // a total cap of 0 (as the dash's): it stops on the point
	}, key)
	arrived := 0
	for frame := 1; frame <= 60 && arrived == 0; frame++ {
		m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Right: 127, Subframe: commands.NoSubframe}, 0.016, frame)
		if m.PullStatus(key) == PullArrived {
			arrived = frame
		}
	}
	if arrived == 0 {
		t.Fatalf("no arrival in 60 ticks: the body at %v, status %d", m.Position, m.PullStatus(key))
	}
	if math.Abs(m.Position[0]-dest[0]) > 1e-3 || math.Abs(m.Position[1]-dest[1]) > 1e-3 || math.Abs(m.Position[2]-dest[2]) > 1e-3 {
		t.Fatalf("arrived at %v in tick %d, want %v", m.Position, arrived, dest)
	}
	if arrived > 45 { // 6.3 m at 10 m/s is 40 ticks of 16 ms
		t.Fatalf("arrived in tick %d, want about 40", arrived)
	}
	if m.flags&pulledFlag == 0 {
		t.Fatalf("the movement state lost flag 0x10 while the pull is hung")
	}
	m.SetPull(nil, key)
	m.Step(commands.Command{Frame: 61, Follows: 60, Subframe: commands.NoSubframe}, 0.016, 61)
	if m.flags&pulledFlag != 0 || m.PullStatus(key) != 0 {
		t.Fatalf("the pull's end left flag 0x10 (flags %#x) or its status %d", m.flags, m.PullStatus(key))
	}
}

// The destination cast moves a point off the surface by the capsule (half the height down off a wall, a
// radius out of it) and slides the growing capsule toward it, so a destination past a wall ends a radius in front of it.
func TestTheDestinationCastStopsTheCapsuleAtAWall(t *testing.T) {
	t.Parallel()
	const wall, size = 2.0, 50.0
	world := collision.NewWorld([]collision.Triangle9{
		{-size, 0, -size, -size, 0, size, size, 0, size}, {-size, 0, -size, size, 0, size, size, 0, -size}, // the floor
		{wall, 0, -size, wall, size, size, wall, size, -size}, {wall, 0, -size, wall, 0, size, wall, size, size}, // the wall, facing -x
	}, nil, nil, "wall", nil)
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New([3]float64{}, 0, world, DefaultData(), 0x8) // a team's category: the map's shapes stop it
	radius, height := m.StanceHeight()
	if radius != 0.5 || height != 2 {
		t.Fatalf("the stance's capsule %v, %v; want the common body's 0.5 and 2", radius, height)
	}
	// 1/(1<<22) = 2^-22 = 2 float32 ULPs at |x|~1 (mantissa 23 bits); cross-CPU rsqrt.
	if o := m.CapsuleOffset([3]float64{-1, 0, 0}); !cmp.Equal(o, [3]float64{-0.5, -1, 0}, cmpopts.EquateApprox(1.0/(1<<22), 0)) {
		t.Fatalf("the offset off a wall facing -x is %v, want (-0.5, -1, 0)", o)
	}
	at, ok := m.CastCapsule([3]float64{0, 0.01, 0}, [3]float64{wall + 2, 0.01, 0})
	if !ok {
		t.Fatal("no cast on a map")
	}
	if at[0] > wall-radius+0.01 || at[0] < wall-radius-0.05 || math.Abs(at[2]) > 1e-3 {
		t.Fatalf("the cast ended at %v, want x a radius (%v) in front of the wall at %v", at, radius, wall)
	}
}

// s170: an ended pull stays in the list until the owner's reconcile prunes it,
// but its flag goes at its state's end + 1, and a checkpoint is taken during the pull and after it: running a tick again from
// the checkpoint gives the same state as the tick did, the list included (Doomfist's Seismic Slam blocked every later
// checkpoint of the s168 run, frames 3488 to the end).
func TestACheckpointKeepsThePullListDuringAndAfterThePull(t *testing.T) {
	t.Parallel()
	m := testMover()
	dest := [3]float64{0, 2, 6}
	dir, way := PullDirection(m.Position, dest)
	key := [3]int{1, 2, 1}
	m.SetPull(&PullConfig{
		Destination: dest, Direction: dir, Top: PullTop(10, 0, way), Accel: 100, Lateral: 0.3, Progress: 1, Stuck: 0.3,
		CapFlat: 10000, CapUp: 10000, CapTotal: 0,
	}, key)
	step := func(frame int) {
		m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Right: 127, Subframe: commands.NoSubframe}, 0.016, frame)
	}
	again := func(frame int) {
		t.Helper()
		cp, ok := m.Checkpoint()
		if !ok {
			t.Fatalf("frame %d: no checkpoint with %d pull entries", frame, len(m.pull.entries))
		}
		step(frame)
		pos, vel, flags, block, n := m.Position, m.Velocity, m.flags, m.pull.block, len(m.pull.entries)
		m.Restore(cp)
		step(frame)
		if m.Position != pos || m.Velocity != vel || m.flags != flags || m.pull.block != block || len(m.pull.entries) != n {
			t.Fatalf("frame %d run again: %v %v %#x %+v %d entries, the tick gave %v %v %#x %+v %d", frame, m.Position, m.Velocity,
				m.flags, m.pull.block, len(m.pull.entries), pos, vel, flags, block, n)
		}
	}
	for frame := 1; frame <= 10; frame++ {
		again(frame)
	}
	if m.flags&pulledFlag == 0 || m.PullStatus(key) != PullFlying {
		t.Fatalf("mid-pull: flags %#x, status %d", m.flags, m.PullStatus(key))
	}
	m.SetPull(nil, key)
	again(11)
	if m.flags&pulledFlag != 0 || m.PullStatus(key) != 0 {
		t.Fatalf("the pull's end + 1 left flag 0x10 (flags %#x) or its status %d", m.flags, m.PullStatus(key))
	}
	if len(m.pull.entries) != 1 || m.pull.entries[0].open || m.pull.entries[0].end != 11 {
		t.Fatalf("the ended pull's entry: %d entries, want one ended at 11 (kept until a reconcile prunes it)", len(m.pull.entries))
	}
	for frame := 12; frame <= 20; frame++ {
		again(frame)
	}
	if m.flags&pulledFlag != 0 {
		t.Fatalf("the ended pull came back: flags %#x", m.flags)
	}
	m.Corrected, m.HasCorrected = 20+m.r.pullPrune, true // a state of the body sent past the prune window
	step(21)
	if len(m.pull.entries) != 0 {
		t.Fatalf("the reconcile past the window kept %d entries", len(m.pull.entries))
	}
}

// TestACutPullKeepsItsSpeedOnlyTowardAnEntity: with KeepCutPull a pull toward another entity (Chain Hook's toward Roadhog) cut
// while it flies keeps its velocity; one toward a point (Shield Bash's, cut on its hit) takes the exit caps, as without it.
func TestACutPullKeepsItsSpeedOnlyTowardAnEntity(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		entity uint32
		keep   bool
	}{{0, false}, {7, true}} {
		m := testMover()
		m.KeepCutPull = true
		m.pull.block.Status = PullFlying
		m.Velocity = [3]float64{0, 0, 50}
		m.pullDeactivate(PullConfig{ExitOnDrop: true, CapFlat: 5, CapUp: 5, CapTotal: 5, Entity: c.entity})
		if kept := m.Velocity[2] == 50; kept != c.keep {
			t.Errorf("entity %d: velocity %v after the cut, kept %v, want %v", c.entity, m.Velocity, kept, c.keep)
		}
	}
}
