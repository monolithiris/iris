// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// Catches (s52, Lijiang's spawn door): the leaf's hulls posed for a command's step at the end of the server's frame, while the
// stock client met them at about the server's time of the command's arrival (stock run 20261107-135851: the client's leaf follows
// the opening from the server's control tick within 10 ms). A command stepped at the tick it came in meets the leaf the end-of-frame
// part (15 ms) behind the server's clock, one stepped a tick later a tick more; the clip time is that much earlier, scaled to the
// time the Anim state plays the clip over (the opening 0x0C80...11, 0.333 s, over 2 s).
func TestS52DoorLeafIsPosedAtTheCommandsArrival(t *testing.T) {
	t.Parallel()
	if got := leafLagOf(500, 500); math.Abs(got-0.015) > 1e-12 {
		t.Errorf("a command stepped at the tick it came in: lag %.4f s, want 0.015", got)
	}
	if got := leafLagOf(501, 500); math.Abs(got-0.031) > 1e-12 {
		t.Errorf("a command stepped a tick after it came in: lag %.4f s, want 0.031", got)
	}
	const seconds = 1.0 / 3
	cases := []struct {
		elapsedMS, playMS int
		lag, want         float64
	}{
		{1000, 2000, 0, 1.0 / 6},
		{1015, 2000, 0.015, 1.0 / 6},
		{1000, 2000, -0.05, 1.0 / 6}, // never ahead of the server
		{10, 0, 0.015, -0.005},       // not begun on the client yet (poseAt clamps to the first frame)
	}
	for _, c := range cases {
		if got := clipTime(c.elapsedMS, c.playMS, seconds, c.lag); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("clipTime(%d, %d, lag %.3f) = %.5f, want %.5f", c.elapsedMS, c.playMS, c.lag, got, c.want)
		}
	}
}
