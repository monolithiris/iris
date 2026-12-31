// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// Catches (s61, the step oracle on Lijiang's spawn-door leaf): the leaf's hulls posed for a command's step at the animation's lag
// (leafLagOf, end of the server's frame less 15 ms), while the stock client's step met them where the server's frame left them:
// with the hulls 15 ms behind, the client's own state of frame 4152 run through one step touched the leaf (flags +0x20000) and
// at 4193 landed on it, where the client's step went on in the air.
func TestS61DoorHullsAreMetAtTheServerFramesClipTime(t *testing.T) {
	t.Parallel()
	if got := hullLagOf(500, 500); math.Abs(got) > 1e-12 {
		t.Errorf("a command stepped at the tick it came in: hull lag %.4f s, want 0", got)
	}
	if got := hullLagOf(501, 500); math.Abs(got-0.016) > 1e-12 {
		t.Errorf("a command stepped a tick after it came in: hull lag %.4f s, want 0.016", got)
	}
	if d := leafLagOf(500, 500) - hullLagOf(500, 500); math.Abs(d-endOfFrame) > 1e-12 {
		t.Errorf("the node frame is %.4f s behind the hulls, want the end-of-frame part %.4f", d, endOfFrame)
	}
}
