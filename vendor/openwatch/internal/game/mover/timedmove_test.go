// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"slices"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/nav"
	"openwatch/internal/game/script/roles"
)

// mantleNav answers the finder's path query with a fixed floor point (ok) or a failure, and counts the queries.
type mantleNav struct {
	floor    [3]float32
	ok       bool
	onePoint bool // the body and the point in one voxel: the path is the body's point alone
	queries  int
}

func (n *mantleNav) WalkFloor(start, end [3]float32) nav.FloorWalk { return nav.FloorWalk{} }

func (n *mantleNav) MantlePath(from, point [3]float32) ([][3]float32, bool) {
	n.queries++
	if !n.ok {
		return nil, false
	}
	if n.onePoint {
		return [][3]float32{from}, true
	}
	return [][3]float32{from, n.floor}, true
}

// A grapple's mantle (STUStatescriptStateVoxelClimb, the timed move's controller type 10) with the hook caught on a wall below a ledge: the
// finder puts the point on the navigation's floor and follows the path there, so the record carries flag 0x20 while
// it runs and the feet end on the ledge's top (the floor point), not on the wall's hook point; a query that fails stores no
// path, the stage is not taken and the body is not carried to the point.
func TestTheGrappleMantleEndsOnTheNavigationFloorOfTheLedge(t *testing.T) {
	t.Parallel()
	hook := [3]float64{1, 0.5, 0}
	top := [3]float32{1.25, 2.1, 0}
	run := func(n *mantleNav) (*Mover, int) {
		m := testMover()
		if n != nil {
			m.nav = n
		}
		m.HangTimedMove([3]int{1, 2, 3}, hook, 0.2)
		flagged := 0
		for frame := 1; frame <= 15; frame++ {
			m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Subframe: commands.NoSubframe}, 0.016, frame)
			if m.Flags()&ledgeFlag != 0 {
				flagged++
			}
		}
		return m, flagged
	}
	m, flagged := run(&mantleNav{floor: top, ok: true})
	if flagged != 15 {
		t.Fatalf("flag 0x20 on %d of 15 frames, want all", flagged)
	}
	for k := range top {
		if math.Abs(m.Position[k]-float64(top[k])) > 0.05 {
			t.Fatalf("feet at %v, want the ledge's floor point %v (the hook point is %v)", m.Position, top, hook)
		}
	}
	n := &mantleNav{}
	m, flagged = run(n)
	if flagged != 15 || m.Position[1] > 0.01 {
		t.Fatalf("failed query: flag 0x20 on %d frames, feet %v; want the flag on and the body left where it stands", flagged, m.Position)
	}
	if n.queries > 2 {
		t.Fatalf("failed query asked %d times with the body and point unmoved, want once (twice at the lift-off)", n.queries)
	}
	m, flagged = run(nil)
	if flagged != 15 || m.Position[0] > 0.01 {
		t.Fatalf("missing navigation: flag 0x20 on %d frames, feet %v; want no movement to the hook", flagged, m.Position)
	}
}

// Catches: a done mantle (the block at status 2) that asks for a path again while its state is still on, or a controller kept
// past its state's end at status 2. CODE: the finder answers true at once while the block is at status 2
// , and the stage then takes the step without touching the velocity (status 2 after the finder:
// the end hook, true). MEASURED (Widowmaker's floor pull on Workshop Expanse, matrix run 20261115-113132 frame 1932): the
// client's record after a one-point path has no flag 0x20 once the state has ended, so a status-2 controller is not kept.
func TestADoneMantleHoldsTheVelocityAndEndsWithItsState(t *testing.T) {
	t.Parallel()
	m := testMover()
	m.Position = [3]float64{0, 5, 0}
	n := &mantleNav{ok: true, onePoint: true}
	m.nav = n
	key := [3]int{1, 2, 3}
	m.HangTimedMove(key, [3]float64{0.1, 5, 0}, 0.2)
	step := func(frame int) {
		m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Subframe: commands.NoSubframe}, 0.016, frame)
	}
	step(1)
	if m.Flags()&ledgeFlag == 0 || m.ledge.Status != ledgeNothing {
		t.Fatalf("after the one-point path: flags %#x status %d, want flag 0x20 and status 2", m.Flags(), m.ledge.Status)
	}
	// the client's words of a held velocity (Practice Range wall pull, run 20261115-101514 frame 2091: C12F6000, 4089D800, C0D92800)
	held := [3]float64{float64(math.Float32frombits(0xC12F6000)), float64(math.Float32frombits(0x4089D800)), float64(math.Float32frombits(0xC0D92800))}
	m.Velocity = held
	m.HangTimedMove(key, [3]float64{0.1, 5, 0}, 0.2) // the state is still on
	step(2)
	if m.Flags()&ledgeFlag == 0 || m.Velocity != held || n.queries != 1 {
		t.Fatalf("a step at status 2: flags %#x velocity %v queries %d; want flag 0x20, velocity %v, one query",
			m.Flags(), m.Velocity, n.queries, held)
	}
	m.DropTimedMove() // the state ends in the update after the step
	step(3)
	if m.Flags()&ledgeFlag != 0 {
		t.Fatalf("the step after the state's end at status 2: flags %#x, want flag 0x20 off", m.Flags())
	}
}

// Catches: an AI host's mantle path that ends where the navigation's query put it, or a player's that gets the AI's extra
// point.: with component 0x56 (AIHost) the finder casts 8 times down 2.5 voxel heights along the path's
// flat direction from 0.25 m before its end, 0.1 m apart, and adds the third walkable hit in a row. On a box (top 1 m, its -x
// face at x 1) with the path's end at x 1.2 the casts at x 0.95 meet nothing within reach, those at 1.05, 1.15 and 1.25 meet
// the top: the end added is (1.25, 1, 0).
func TestAnAIHostsMantlePathEndsOnTheThirdWalkableCast(t *testing.T) {
	t.Parallel()
	world := boxWorld([3]float64{1, 0, -1}, [3]float64{3, 1, 1})
	path := [][3]float64{{0, 0.35, 0}, {1.2, 1.1, 0}}
	for _, ai := range []bool{false, true} {
		d := DefaultData()
		d.AIHost = ai
		ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
		m := ms.New([3]float64{}, 0, world, d, 0x8)
		got := m.mantleResnap(slices.Clone(path))
		if !ai {
			if len(got) != 2 {
				t.Fatalf("a player's path %v, want it as the query gave it", got)
			}
			continue
		}
		if len(got) != 3 || math.Abs(got[2][0]-1.25) > 1e-4 || math.Abs(got[2][1]-1) > 1e-4 || got[2][2] != 0 {
			t.Fatalf("an AI host's path %v, want (1.25, 1, 0) added", got)
		}
	}
}
