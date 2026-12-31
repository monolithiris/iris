// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/contacts"
	"openwatch/internal/game/script/roles"
)

// testRope is the data's one rope (graph 0x14E4 pos 47: the offset (0, 0.7, 0), m_distance 9999, m_stuckTimeout 0.2, m_autoRetractMin
// 6 (v6734 as the sessions had it), m_autoRetractMax 9999, m_autoRetract true, m_lineSpeed 0 (v1002), m_minimumUpSpeedToFall 1) with its anchor at.
func testRope(at [3]float64) RopeConfig {
	return RopeConfig{Point: at, Offset: [3]float64{0, 0.7, 0}, StartLength: 9999, BreakTime: 0.2, MinLength: 6, MaxLength: 9999,
		Reel: true, LiftSpeed: 1}
}

// ropeMover is a mover over a floor at y 0, its feet at feet, with the rope cfg hung (the list's step of a tick's start).
func ropeMover(feet [3]float64, cfg RopeConfig) *Mover {
	const size = 100.0
	world := collision.NewWorld([]collision.Triangle9{
		{-size, 0, -size, -size, 0, size, size, 0, size}, {-size, 0, -size, size, 0, size, size, 0, -size},
	}, nil, nil, "floor", nil)
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	m := ms.New(feet, 0, world, DefaultData(), 0x8)
	m.quantaUS = 16000
	m.SetRope(&cfg, [3]int{1, 21, 1})
	m.ropeHang(1)
	return m
}

// The reel: the length becomes the distance from the attach point to the anchor when that is shorter, grows by the
// rate times the tick and is held to the range; a rope without the reel keeps its length.
func TestTheRopeReelsToTheDistanceWithinItsRange(t *testing.T) {
	t.Parallel()
	cfg := testRope([3]float64{0, 0.7, 8}) // 8 m from the attach point
	m := ropeMover([3]float64{}, cfg)
	if b, ok := m.Rope(); !ok || b.Status != ropeHeld || b.Length != 9999 {
		t.Fatalf("the activation's block %+v (hung %v), want held at the start length 9999", b, ok)
	}
	m.ropeReel(0.016)
	if b, _ := m.Rope(); b.Length != 8 {
		t.Fatalf("the reel left the length %v, want the distance 8", b.Length)
	}
	hang := func() { m.SetRope(&cfg, [3]int{1, 21, 1}); m.ropeHang(1) } // the same rope configured again
	cfg.Point = [3]float64{0, 0.7, 3}                                   // within the 6 m minimum
	hang()
	m.ropeReel(0.016)
	if b, _ := m.Rope(); b.Length != 6 {
		t.Fatalf("the reel left the length %v, want the minimum 6", b.Length)
	}
	cfg.Rate, cfg.MinLength = 10, 1
	hang()
	m.ropeReel(0.016)
	if b, _ := m.Rope(); math.Abs(b.Length-f32(3+0.16)) > 1e-6 || b.Rate != 10 {
		t.Fatalf("the reel left the length %v at the rate %v, want 3.16 at 10", b.Length, b.Rate)
	}
	cfg.Reel = false
	cfg.Point = [3]float64{0, 0.7, 1}
	hang()
	m.ropeReel(0.016)
	if b, _ := m.Rope(); math.Abs(b.Length-f32(3+0.16)) > 1e-6 {
		t.Fatalf("a rope without the reel changed its length to %v", b.Length)
	}
}

// A body that falls on a rope stays on the sphere of its length about the anchor:
// without the rope it falls straight down, past the length.
func TestARopeHoldsAFallingBodyOnItsSphere(t *testing.T) {
	t.Parallel()
	anchor := [3]float64{3, 5.7, 0}
	cfg := RopeConfig{Point: anchor, Offset: [3]float64{0, 0.7, 0}, StartLength: 3, MinLength: 0, MaxLength: 9999, LiftSpeed: 1}
	for _, roped := range []bool{true, false} {
		m := ropeMover([3]float64{0, 5, 0}, cfg)
		if !roped {
			m.SetRope(nil, [3]int{})
		}
		for frame := 1; frame <= 30; frame++ {
			m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Subframe: commands.NoSubframe}, 0.016, frame)
		}
		d := sub3(anchor, [3]float64{m.Position[0], m.Position[1] + 0.7, m.Position[2]})
		distance := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
		if roped && (math.Abs(distance-3) > 3e-3 || m.Position[0] < 0.5 || m.Velocity[0] <= 0) {
			t.Fatalf("on the rope the body ended %.4f m from the anchor at %v, moving %v; want 3 m, swung toward +x", distance, m.Position, m.Velocity)
		}
		if !roped && (distance < 3.5 || m.Position[0] != 0) {
			t.Fatalf("without the rope the body ended %.4f m from the anchor at %v; want it fallen straight past 3 m", distance, m.Position)
		}
	}
}

// The step after the move breaks a held rope whose counted frames last its break time and still asks for
// the second move; the count counts a frame past the length plus the slack and starts again within it.
func TestARopeBreaksAfterItsFramesPastTheLength(t *testing.T) {
	t.Parallel()
	m := ropeMover([3]float64{0, 5, 0}, testRope([3]float64{0, 5.7, 2}))
	m.ropes.hung.block.Length = 1
	m.ropeCount() // 2 m from the anchor, past 1 + 0.5
	if b, _ := m.Rope(); b.Frames != 1 {
		t.Fatalf("the count left %d frames past the length, want 1", b.Frames)
	}
	m.ropes.hung.block.Length = 1.6
	m.ropeCount()
	if b, _ := m.Rope(); b.Frames != 0 {
		t.Fatalf("the count left %d frames within the slack, want 0", b.Frames)
	}
	m.ropes.hung.block.Frames = 12 // 0.192 s: under the break time
	if _, asked := m.ropeAfterMove(0.016); !asked {
		t.Fatal("a held rope did not ask for the second move")
	}
	if b, _ := m.Rope(); b.Status != ropeHeld {
		t.Fatalf("the rope broke after 12 frames: %+v", b)
	}
	m.ropes.hung.block.Frames = 13 // 0.208 s
	correction, asked := m.ropeAfterMove(0.016)
	if b, _ := m.Rope(); b.Status != ropeBroken || !asked || correction != [3]float64{} {
		t.Fatalf("after 13 frames the block %+v, asked %v, correction %v; want broken, asked, none", b, asked, correction)
	}
	if _, asked := m.ropeAfterMove(0.016); asked {
		t.Fatal("a broken rope asked for the second move")
	}
}

// Each character move sets the touching flag from its own contacts (the wrapper clears it and sets it at
// when the move's output list +0x20C is not empty): a second move that meets nothing clears the flag the main move set.
func TestTheSecondMoveSetsTheTouchingFlagFromItsOwnPlanes(t *testing.T) {
	t.Parallel()
	m := ropeMover([3]float64{0, 5, 0}, testRope([3]float64{0, 5.7, 2}))
	m.flags |= touchingFlag
	m.secondMove([3]float64{}, 0.016)
	if m.flags&touchingFlag != 0 {
		t.Fatal("a second move in the air kept the main move's touching flag")
	}
	m.touched(contacts.MoveResult{Touching: true, Planes: []contacts.Plane{plane(0, 1, 0, false)}})
	if m.flags&touchingFlag == 0 {
		t.Fatal("a move that left a plane did not set the touching flag")
	}
}

// The touching flag counts every contact the last round pushed against (pushes each constraint whose
// impulse is above zero into the output list +0x20C the wrapper tests), a soft friendly overlap or a capped one
// too; only the clip planes drop those. A move that pushed only against a friend still touches.
func TestASoftOrCappedContactSetsTheTouchingFlagWithoutAPlane(t *testing.T) {
	t.Parallel()
	m := ropeMover([3]float64{0, 5, 0}, testRope([3]float64{0, 5.7, 2}))
	m.touched(contacts.MoveResult{Touching: true})
	if m.flags&touchingFlag == 0 {
		t.Fatal("a move that pushed against a soft or capped contact (no clip plane) did not set the touching flag")
	}
	m.touched(contacts.MoveResult{})
	if m.flags&touchingFlag != 0 {
		t.Fatal("a move that pushed against nothing kept the touching flag")
	}
}

// The list's step: a hung rope keeps its block while its state stays on; behind a rope whose state ended, still
// listed, a new one is deactivated and activated again every tick, so its length is the start length again at each.
func TestARopeBehindAnEndedOneIsActivatedEveryTick(t *testing.T) {
	t.Parallel()
	cfg := testRope([3]float64{0, 0.7, 8})
	cfg.Reel = false
	m := ropeMover([3]float64{}, cfg)
	m.ropes.hung.block.Length = 3
	m.ropeHang(2)
	if b, _ := m.Rope(); b.Length != 3 {
		t.Fatalf("the hung rope's block went at the next tick: length %v", b.Length)
	}
	m.SetRope(nil, [3]int{})
	m.ropeHang(3)
	if _, ok := m.Rope(); ok {
		t.Fatal("the rope stayed hung after its state")
	}
	m.SetRope(&cfg, [3]int{1, 21, 2})
	m.ropeHang(4)
	m.ropes.hung.block.Length = 3
	m.ropeHang(5)
	if b, ok := m.Rope(); !ok || b.Length != 9999 {
		t.Fatalf("behind the ended rope the new one kept its length %v (hung %v), want the start length 9999", b.Length, ok)
	}
}

// The anchor of a rope on an entity is the kept point put in the world by the entity's frame now. Once the entity is
// gone the anchor stays where it last was: the kept point is the entity's, and read as a world point it is near the map's origin.
func TestARopesAnchorRidesItsEntityAndStaysWhereItGoes(t *testing.T) {
	t.Parallel()
	cfg := testRope([3]float64{1, 0, 0})
	cfg.Entity = 7
	m := ropeMover([3]float64{}, testRope([3]float64{0, 9, 0}))
	s := math.Sqrt(0.5)
	x, there := 10.0, true
	m.SetEntityFrames(func(e uint32) ([3]float64, [4]float64, bool) {
		return [3]float64{x, 2, 0}, [4]float64{0, s, 0, s}, e == 7 && there // a quarter turn about +y
	})
	check := func(when string, want [3]float64) {
		t.Helper()
		if a := m.ropeAnchor(); math.Abs(a[0]-want[0]) > 1e-6 || math.Abs(a[1]-want[1]) > 1e-6 || math.Abs(a[2]-want[2]) > 1e-6 {
			t.Fatalf("%s the anchor is %v, want %v", when, a, want)
		}
	}
	tick := 1
	hang := func() { tick++; m.SetRope(&cfg, [3]int{1, 21, 1}); m.ropeHang(tick) }
	hang()
	check("on the entity", [3]float64{10, 2, -1})
	x = 12
	hang()
	check("on the entity that moved", [3]float64{12, 2, -1})
	there = false
	hang() // the state is still on, its fields read again
	check("with the entity gone", [3]float64{12, 2, -1})
	cfg.Entity, cfg.Point = 0, [3]float64{3, 4, 5}
	hang()
	check("on the map", [3]float64{3, 4, 5})
}

// A second claw behind an ended rope still listed is activated again at every tick (TestARopeBehindAnEndedOneIsActivatedEveryTick),
// but activation writes only the body's block: the modifier keeps its anchor. So once the second claw's
// entity is gone its anchor stays where it last was, not its kept point read as a world point near the map's origin.
func TestASecondClawBehindAnEndedRopeKeepsItsAnchorWhenItsEntityGoes(t *testing.T) {
	t.Parallel()
	m := ropeMover([3]float64{}, testRope([3]float64{0, 9, 0}))
	m.SetRope(nil, [3]int{})
	m.ropeHang(2)
	cfg := testRope([3]float64{1, 0, 0})
	cfg.Entity = 7
	there := true
	m.SetEntityFrames(func(e uint32) ([3]float64, [4]float64, bool) {
		return [3]float64{10, 2, 0}, [4]float64{0, 0, 0, 1}, e == 7 && there
	})
	for tick := 3; tick <= 6; tick++ {
		if tick == 5 {
			there = false
		}
		m.SetRope(&cfg, [3]int{1, 21, 2})
		m.ropeHang(tick)
		a, ok := m.RopeAnchor()
		if !ok || math.Abs(a[0]-11) > 1e-6 || math.Abs(a[1]-2) > 1e-6 || math.Abs(a[2]) > 1e-6 {
			t.Fatalf("tick %d (entity there %v): the anchor is %v (hung %v), want [11 2 0]", tick, there, a, ok)
		}
	}
}

// The step puts the rope's length and rate on the grid with the state after the move.
func TestTheStepPutsTheRopesBlockOnTheGrid(t *testing.T) {
	t.Parallel()
	cfg := testRope([3]float64{0, 0.7, 8.0001})
	cfg.MinLength, cfg.Rate = 0, 0.3
	m := ropeMover([3]float64{}, cfg)
	m.Step(commands.Command{Frame: 1, Follows: 0, Subframe: commands.NoSubframe}, 0.016, 1)
	b, _ := m.Rope()
	if b.Length != quantise(b.Length) || b.Rate != quantise(0.3) {
		t.Fatalf("the block's length %v and rate %v are off the grid", b.Length, b.Rate)
	}
}
