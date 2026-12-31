// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import (
	"testing"

	"openwatch/internal/game/commands"
)

// stepFrames runs the mover's ticks of command frames from..to, calling each(frame) after each.
func stepFrames(m *Mover, from, to int, each func(frame int)) {
	for f := from; f <= to; f++ {
		m.Step(commands.Command{Frame: uint32(f), Follows: uint32(f - 1), Subframe: commands.NoSubframe}, 0.016, f)
		if each != nil {
			each(f)
		}
	}
}

// A push hangs a mod of the ground deceleration (index 4, multiply, 0.01) from its own tick for 20 ticks,
// and nothing else: the ground acceleration stays the ground's and the air deceleration the body's, and the state has no
// knockback frame.
func TestAPushHangsAGroundDecelerationModForTwentyTicks(t *testing.T) {
	t.Parallel()
	m := testMover()
	stepFrames(m, 1, 1, nil)
	plain := m.values
	m.Knock([3]float64{3, 0, 0})
	cut := 0
	stepFrames(m, 2, 30, func(frame int) {
		v := m.values
		if f32(v.AccelGround) != f32(plain.AccelGround) || f32(v.DecelAirBase) != f32(plain.DecelAirBase) || f32(v.DecelAirPerSpeed) != f32(plain.DecelAirPerSpeed) {
			t.Fatalf("frame %d: the push changed the ground acceleration or the air deceleration: %+v, was %+v", frame, v, plain)
		}
		switch f32(v.DecelGroundPerSpeed) {
		case f32(plain.DecelGroundPerSpeed * f32(0.01)):
			if frame >= 2+20 {
				t.Fatalf("frame %d: the ground deceleration is still cut", frame)
			}
			cut++
		case f32(plain.DecelGroundPerSpeed):
		default:
			t.Fatalf("frame %d: ground deceleration %v, want %v or a hundredth of it", frame, v.DecelGroundPerSpeed, plain.DecelGroundPerSpeed)
		}
	})
	if cut != 20 {
		t.Fatalf("the ground deceleration was cut on %d ticks, want 20", cut)
	}
}

// The push's mod folds with the statescript's by priority: a set of the ground deceleration at a higher priority than
// the push's 0 comes after it and undoes it, one at a lower priority comes before it and is cut.
func TestAPushModFoldsWithTheStatescriptsByPriority(t *testing.T) {
	t.Parallel()
	decel := func(priority float64) float64 {
		m := testMover()
		m.TrackMods(map[ModKey]ModSpec{{1, 1, 1}: {Index: modDecelGround, Op: OpSet, Value: 2, Priority: priority}}, 0)
		stepFrames(m, 1, 1, nil)
		m.Knock([3]float64{3, 0, 0})
		stepFrames(m, 2, 2, nil)
		return m.values.DecelGroundPerSpeed / m.data.DecelGroundPerSpeed
	}
	if after, before := decel(1), decel(-1); after < 1.99 || after > 2.01 || before < 0.0199 || before > 0.0201 {
		t.Fatalf("the ground deceleration's scalar is %v under a set at priority 1 and %v at -1, want 2 and 0.02", after, before)
	}
}
