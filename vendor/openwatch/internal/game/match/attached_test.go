// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"
)

// An Attach's offset is in its parent's frame: a parent turned a quarter (16384 s16 units) carries an offset straight ahead,
// (0, 0, 1), to its +X, as the mover turns the rope's attach point by the body's yaw.
func TestAnAttachsOffsetTurnsWithItsParentsYaw(t *testing.T) {
	t.Parallel()
	got := yawTurned([3]float64{0, 1.6, 1}, 16384)
	if math.Abs(got[0]-1) > 1e-9 || got[1] != 1.6 || math.Abs(got[2]) > 1e-9 {
		t.Fatalf("the offset turned a quarter is %v, want (1, 1.6, 0)", got)
	}
}
