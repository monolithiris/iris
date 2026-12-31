// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package commands

import "testing"

func TestLimitViewDelayHoldsClaimsToTheLimit(t *testing.T) {
	const quanta = 16000
	input := []Command{{Extra: 80, Subframe: 255}, {Extra: 60000, Subframe: 255}, {Extra: 500, Subframe: 0}}
	if n := LimitViewDelay(input, quanta, 300); n != 2 {
		t.Fatalf("limited %d commands, want 2", n)
	}
	for i, want := range []float64{0.080, 0.300, 0.300} {
		if got := input[i].ViewDelay(quanta); got < want-1e-9 || got > want+1e-9 {
			t.Errorf("command %d: view delay %.3f s, want %.3f", i, got, want)
		}
	}
}
