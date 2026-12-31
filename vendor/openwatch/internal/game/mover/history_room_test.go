// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mover

import "testing"

// The history keeps its newest states in order while it moves on in its own room, and a checkpoint taken on the way still holds
// what it held then.
func TestHistoryMovesOnInItsRoom(t *testing.T) {
	m := testMover()
	check := func(what string, h []Snapshot, last int) {
		t.Helper()
		if want := min(last, m.r.history); len(h) != want {
			t.Fatalf("%s at frame %d: %d states, want %d", what, last, len(h), want)
		}
		for i, s := range h {
			if want := last - len(h) + 1 + i; s.Frame != want {
				t.Fatalf("%s at frame %d: state %d is of frame %d, want %d", what, last, i, s.Frame, want)
			}
		}
	}
	const mark = 100
	var c *Checkpoint
	for frame := 1; frame <= 5*m.r.history; frame++ {
		m.keepSnapshot(frame)
		check("history", m.history, frame)
		if frame == mark {
			c, _ = m.Checkpoint()
		}
	}
	m.Restore(c)
	check("restored", m.history, mark)
	for frame := mark + 1; frame <= mark+5*m.r.history; frame++ {
		m.keepSnapshot(frame)
		check("after the restore", m.history, frame)
	}
	if made := testing.AllocsPerRun(4*m.r.history, func() { m.keepSnapshot(0) }); made != 0 {
		t.Fatalf("a full history allocates %v times a tick", made)
	}
}
