// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package sendpace

import (
	"testing"
	"time"
)

func TestSendersShareTheRate(t *testing.T) {
	p, now := New(1000), time.Unix(100, 0)
	for i, want := range []time.Duration{0, 500 * time.Millisecond, time.Second} {
		if got := p.reserve(500, now); got != want {
			t.Errorf("send %d waits %v, want %v", i, got, want)
		}
	}
	if got := p.reserve(500, now.Add(10*time.Second)); got != 0 {
		t.Errorf("a send after a quiet spell waits %v", got)
	}
}
