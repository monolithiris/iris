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

// rewindMover is a mover of the default body over a floor at y 0, its feet on it at the origin.
func rewindMover() *Mover {
	const size = 1000.0
	world := collision.NewWorld([]collision.Triangle9{
		{-size, 0, -size, -size, 0, size, size, 0, size}, {-size, 0, -size, size, 0, size, size, 0, -size},
	}, nil, nil, "floor", nil)
	ms := NewMovers(nil, Config{Constants: clientconst.Default(), Roles: roles.Default()})
	return ms.New([3]float64{}, 0, world, DefaultData(), 0x8)
}

// rewindStep runs one command frame of 16 ms.
func rewindStep(m *Mover, frame int, c commands.Command) {
	c.Frame, c.Subframe = uint32(frame), commands.NoSubframe
	m.Step(c, 0.016, frame)
}

// A rewind holds the body still where it began for the first half of its length's frames and on its keeper's entry for the
// second (the client's mover holds where it is put; its rewinder eases only the drawn body, and its end flash is
// drawn on the held mover), while the step's velocity goes on from the input; then the body walks on from there.
func TestARewindHoldsTheBodyWhereItBeganAndEndsOnItsKeepersEntry(t *testing.T) {
	t.Parallel()
	m := rewindMover()
	for frame := 1; frame <= 100; frame++ {
		rewindStep(m, frame, commands.Command{Forward: 127, Yaw: frame * 40})
	}
	began, at := m.Position, [3]float64{1.25, 0, -2.5}
	m.Rewind(at, 0.08) // 5 frames
	for frame := 101; frame <= 105; frame++ {
		rewindStep(m, frame, commands.Command{Forward: 127})
		want := began
		if frame >= 103 { // the second half: frames 103-105, left 2, 1, 0 of half 2
			want = at
		}
		if m.Position != want {
			t.Fatalf("frame %d: at %v, want held at %v", frame, m.Position, want)
		}
		if m.Velocity[0] == 0 && m.Velocity[2] == 0 {
			t.Fatalf("frame %d: no velocity, want the walk's: the step runs under the hold, which pins only the place", frame)
		}
	}
	if m.Rewinding() {
		t.Fatal("the hold outlasted its 5 frames")
	}
	rewindStep(m, 106, commands.Command{Forward: 127})
	if m.Position == at {
		t.Fatal("the body did not walk on after the hold")
	}
}
