// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: the owned-entity count skipping an entity whose pools have no most (is
// false there: it counts), or counting one at 0 of a most.
func TestTheOwnedCountSkipsOnlyTheDead(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		now, most float64
		want      bool
	}{{100, 100, true}, {0, 100, false}, {1e-9, 100, false}, {0, 0, true}, {0.5, 100, true}} {
		if got := notDeadPools(c.now, c.most); got != c.want {
			t.Errorf("now %v most %v: %v, want %v", c.now, c.most, got, c.want)
		}
	}
}
