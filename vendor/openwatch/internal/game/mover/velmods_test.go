// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"math"
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/script/roles"
)

// testMover is a mover of the default body on a flat floor, run by the shipped tables.
func testMover() *Mover {
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	return ms.New([3]float64{}, 0, nil, DefaultData(), 0)
}

func near(a, b [3]float64) bool {
	for k := range a {
		if math.Abs(a[k]-b[k]) > 1e-5 {
			return false
		}
	}
	return true
}

// An entry of kind 3 pushes the velocity up to at least the vertical part's speed and the horizontal part's speed, each along its
// own direction; a velocity past them keeps its own.
func TestAnAtLeastEntryPushesTheFlatAndVerticalPartsApart(t *testing.T) {
	t.Parallel()
	m := testMover()
	m.Velocity = [3]float64{1, 1, 0}
	m.HangVelocity(VelocityEntry{Kind: KindAtLeast, Op: OpSet, Vec: [3]float64{5, 3, 0}, Start: 0, End: 1})
	m.pushPhase(0)
	if !near(m.Velocity, [3]float64{5, 3, 0}) {
		t.Fatalf("velocity %v, want (5, 3, 0)", m.Velocity)
	}
	m = testMover()
	m.Velocity = [3]float64{8, 4, 2}
	m.HangVelocity(VelocityEntry{Kind: KindAtLeast, Op: OpSet, Vec: [3]float64{5, 3, 0}, Start: 0, End: 1})
	m.pushPhase(0)
	if m.Velocity != [3]float64{8, 4, 2} {
		t.Fatalf("a velocity past the push became %v", m.Velocity)
	}
}

// An entry of kind 4 pushes the velocity up to at least the vector's speed along the whole vector.
func TestAnAtLeast3DEntryPushesAlongTheWholeVector(t *testing.T) {
	t.Parallel()
	m := testMover()
	m.HangVelocity(VelocityEntry{Kind: KindAtLeast3D, Op: OpAdd, Vec: [3]float64{3, 4, 0}, Start: 0, End: 1})
	m.pushPhase(0)
	if !near(m.Velocity, [3]float64{3, 4, 0}) {
		t.Fatalf("velocity %v, want (3, 4, 0)", m.Velocity)
	}
}

// A steering entry turns the throttles by the angle from the facing to the direction it makes of the facing: facing
// +z, steered to +x, the forward throttle becomes a strafe of the same length.
func TestASteerEntryTurnsTheThrottles(t *testing.T) {
	t.Parallel()
	m := testMover()
	if r, f := m.steerThrottles(0, 1, 0); r != 0 || f != 1 {
		t.Fatalf("with no steering the throttles became (%v, %v)", r, f)
	}
	m.HangVelocity(VelocityEntry{Kind: KindSteer, Op: OpSet, Vec: [3]float64{1, 0, 0}, Start: 0, End: 1})
	r, f := m.steerThrottles(0, 1, 0)
	if math.Abs(math.Abs(r)-1) > 1e-6 || math.Abs(f) > 1e-6 {
		t.Fatalf("steered throttles (%v, %v), want a full strafe", r, f)
	}
}

// walked is how far a body walks forward in ticks command frames, under a mod of index set to value from the start.
func walked(index int, value float64, ticks int) float64 {
	m := testMover()
	if index >= 0 {
		m.TrackMods(map[ModKey]ModSpec{{1, 1, 1}: {Index: index, Op: OpSet, Value: value}}, 0)
	}
	for frame := 1; frame <= ticks; frame++ {
		m.Step(commands.Command{Frame: uint32(frame), Follows: uint32(frame - 1), Forward: 127, Subframe: commands.NoSubframe}, 0.016, frame)
	}
	return math.Hypot(m.Position[0], m.Position[2])
}

// The time scale mod (index 27) scales the move's step: at 0 the body does not move.
func TestTheTimeScaleModScalesTheMovesStep(t *testing.T) {
	t.Parallel()
	if d := walked(-1, 0, 10); d < 0.1 {
		t.Fatalf("the body walked %v m in 10 ticks", d)
	}
	if d := walked(timeScaleMod, 0, 10); d != 0 {
		t.Fatalf("under a time scale of 0 the body walked %v m", d)
	}
}

// The knockback scale mod (index 0x1A) scales a push: at 0 the body takes none, and hangs no mod.
func TestTheKnockbackScaleModScalesAPush(t *testing.T) {
	t.Parallel()
	pushed := func(scale float64) (*Mover, float64) {
		m := testMover()
		m.TrackMods(map[ModKey]ModSpec{{1, 1, 1}: {Index: knockScaleMod, Op: OpSet, Value: scale}}, 0)
		m.Step(commands.Command{Frame: 1, Subframe: commands.NoSubframe}, 0.016, 1)
		m.Knock([3]float64{0, 8, 0})
		m.Step(commands.Command{Frame: 2, Follows: 1, Subframe: commands.NoSubframe}, 0.016, 2)
		return m, m.Velocity[1]
	}
	whole, half := 0.0, 0.0
	_, whole = pushed(1)
	_, half = pushed(0.5)
	if whole < 7 || math.Abs(whole-half-4) > 0.01 { // the same tick takes the same off both
		t.Fatalf("vertical speed %v after a push of 8 and %v under a scale of 0.5", whole, half)
	}
	m, none := pushed(0)
	if mods := m.ActiveMods(); none > 0 || len(mods) != 1 {
		t.Fatalf("under a scale of 0 the vertical speed is %v and the mods are %+v (want only the scale's)", none, mods)
	}
}

// The state keeps the throttles the move reads, as the mods shaped them: under a strafe intent
// set to 0 and a backward intent of 0.4, a command of (127, -127) is kept as (0, -50) (trunc(0.4 x 127) = 50), and the last
// input's throttles are the same.
func TestTheStateKeepsTheShapedThrottles(t *testing.T) {
	t.Parallel()
	m := testMover()
	m.TrackMods(map[ModKey]ModSpec{{1, 1, 1}: {Index: strafeIntent, Op: OpSet, Value: 0},
		{1, 1, 2}: {Index: backwardIntent, Op: OpMultiply, Value: 0.4}}, 0)
	m.Step(commands.Command{Frame: 1, Follows: 0, Right: 127, Forward: -127, Subframe: commands.NoSubframe}, 0.016, 1)
	if got := m.Throttles(); got != [2]int{0, -50} {
		t.Fatalf("the state's throttles %v, want the shaped (0, -50)", got)
	}
	if got := m.InputThrottles(); got != [2]int{0, -50} {
		t.Fatalf("the last input's throttles %v, want (0, -50)", got)
	}
}

// The eye height is the stance's eye plus the spring's offset plus the statescript's offset, in float32: standing
// 1.55, with the spring at -0.25 and an offset of -0.5 it is 0.8.
func TestTheEyeHeightAddsTheSpringAndTheOffset(t *testing.T) {
	t.Parallel()
	m := testMover()
	if got := m.EyeHeight(); got != f32(1.55) {
		t.Fatalf("the standing eye %v, want 1.55", got)
	}
	m.spring = -0.25
	m.SetEyeOffset(-0.5)
	if want := f32(f32(1.55-0.25) - 0.5); m.EyeHeight() != want {
		t.Fatalf("the eye %v, want %v", m.EyeHeight(), want)
	}
}

// A discontinuous move raises the break counter of the newest state and of every state after it, which the owner's records carry.
func TestADiscontinuousMoveRaisesTheBreakCounter(t *testing.T) {
	t.Parallel()
	m := testMover()
	m.Step(commands.Command{Frame: 1, Subframe: commands.NoSubframe}, 0.016, 1)
	m.Discontinue()
	if h := m.History(); m.Break() != 1 || len(h) == 0 || h[len(h)-1].Break != 1 {
		t.Fatalf("after a jump the counter is %d and the newest state's %v, want 1", m.Break(), h)
	}
	m.Step(commands.Command{Frame: 2, Follows: 1, Subframe: commands.NoSubframe}, 0.016, 2)
	if s := m.Snapshot(2); s.Break != 1 {
		t.Fatalf("the next state's counter is %d, want 1", s.Break)
	}
}
