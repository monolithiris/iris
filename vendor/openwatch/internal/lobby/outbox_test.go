// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"testing"
	"time"
)

func TestOutboxReusesSingleFrameAndSkipsEmptyDrainTimer(t *testing.T) {
	o := newOutbox()
	frame := []byte{1}
	allocations := testing.AllocsPerRun(30, func() {
		place, err := o.push(frame)
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := o.next(); !ok || &got[0] != &frame[0] {
			t.Fatal("writer got a different frame")
		}
		o.written()
		o.drainTo(place, time.Second)
		o.drain(time.Second)
	})
	if allocations != 0 {
		t.Fatalf("got %.0f allocations per frame and drain, want 0", allocations)
	}
}

func TestOutboxClearsInlineSlotAfterBurst(t *testing.T) {
	o := newOutbox()
	if _, err := o.push([]byte{1}); err != nil {
		t.Fatal(err)
	}
	if err := o.pushRun([][]byte{{2}, {3}}); err != nil {
		t.Fatal(err)
	}
	for want := byte(1); want <= 3; want++ {
		got, ok := o.next()
		if !ok || len(got) != 1 || got[0] != want {
			t.Fatalf("frame %d: got %v, ready %t", want, got, ok)
		}
		o.written()
		if o.single[0] != nil {
			t.Fatal("inline slot still retains a frame")
		}
	}
	if len(o.frames) != 0 || cap(o.frames) != 1 {
		t.Fatal("outbox kept the burst buffer")
	}
}
