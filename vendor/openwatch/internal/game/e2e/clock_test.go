// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"testing"
	"time"
)

// The fight bench's clock moves in steps well under a millisecond and reads a sleep as long as it was: time.Now on Windows moved
// in steps of up to 10 ms (precise).
func TestTheBenchClockReadsFinely(t *testing.T) {
	began := preciseNow()
	var step time.Duration
	for step == 0 {
		step = began.since()
	}
	if step < 0 || step >= 100*time.Microsecond {
		t.Fatalf("the clock's first step was %v", step)
	}
	began = preciseNow()
	time.Sleep(20 * time.Millisecond)
	if d := began.since(); d < 19*time.Millisecond || d > 500*time.Millisecond {
		t.Fatalf("a 20 ms sleep read %v", d)
	}
}
