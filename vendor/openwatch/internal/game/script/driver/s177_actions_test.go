// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "testing"

// Catches: an action byte past 19 pressing nothing (the server's table stopped at the weapon slots and the wheel): the client's
// table maps all 45, e.g. 42 logical 81 (H, the Practice Range computer's button 0x265F n35) and 43 90.
func TestEveryClientActionBytePressesItsLogicalButton(t *testing.T) {
	t.Parallel()
	for action, want := range map[int]int{1: 15, 9: 71, 19: 99, 20: 100, 29: 133, 38: 142, 41: 109, 42: 81, 43: 90, 44: 2, 45: 3} {
		edges := ButtonEdges(0, 0, action)
		if len(edges) != 2 || edges[0].Button != want || !edges[0].Pressed || edges[1].Button != want || edges[1].Pressed {
			t.Errorf("action %d: edges %v, want a press and release of logical %d", action, edges, want)
		}
	}
	for _, action := range []int{0, 46, -1} {
		if edges := ButtonEdges(0, 0, action); len(edges) != 0 {
			t.Errorf("action %d: edges %v, want none", action, edges)
		}
	}
}
