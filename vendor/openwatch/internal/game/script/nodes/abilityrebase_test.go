// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// The client stores the cooldown back at every 16 ms update, so the left value falls in float steps; at the
// end timer, set once for round(left / rate * 1000) ms, a remainder can be left and the key stays lit one more update
// . A single subtraction from the start (the old server rule) reads 0.
func TestTheCooldownRebaseLeavesTheFloatRemainderOfEachUpdate(t *testing.T) {
	t.Parallel()
	found := false
	for _, cooldown := range []float64{1, 1.5, 2, 3, 4, 5, 6, 7, 8, 10, 12} {
		left := expr.F32(cooldown)
		due := expr.RoundHalfAway(expr.F32(left * 1000.0))
		now := 0
		for now+16 <= due {
			left = rebasedLeft(left, 16, 1)
			now += 16
		}
		left = rebasedLeft(left, float64(due-now), 1)
		single := atLeastZero(expr.F32(expr.F32(expr.F32(float64(due))*-ms()) + expr.F32(cooldown)))
		if single != 0 {
			t.Fatalf("cooldown %v: one subtraction leaves %v", cooldown, single)
		}
		if left > 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("no cooldown keeps a remainder after per-update re-bases")
	}
}

// The restart posts its end only while some cooldown is left and the rate is above the client's epsilon
// 0x37480000 (1.1920929e-05), as the re-base does: a rate at or under it (a cooldown frozen by a modifier near -1)
// posts no end, where the restart once posted one for any rate above 0, billions of ms out.
func TestTheCooldownEndComesOnlyAboveTheClientsRateEpsilon(t *testing.T) {
	t.Parallel()
	if ms, ok := endDelay(2, 1); !ok || ms != 2000 {
		t.Errorf("2 s at rate 1: %d ms (%v), want 2000", ms, ok)
	}
	if ms, ok := endDelay(0.0001, 1); !ok || ms != 1 {
		t.Errorf("0.1 ms at rate 1: %d ms (%v), want at least 1", ms, ok)
	}
	for _, rate := range []float64{0, expr.F32(5e-6), cooldownEpsilon} {
		if ms, ok := endDelay(2, rate); ok {
			t.Errorf("rate %g: an end in %d ms, want none", rate, ms)
		}
	}
	if _, ok := endDelay(0, 1); ok {
		t.Error("nothing left: an end, want none")
	}
}
