// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// A body whose friendly collision resolution is off
// meets no body of its team, from either side, and its foes still meet it.
func TestABodyWithoutFriendlyResolutionMeetsNoAlly(t *testing.T) {
	m := &Match{}
	if m.unresolved(1, 2) {
		t.Fatal("two bodies collide by default")
	}
	m.resolveFriendly(2, false)
	if !m.unresolved(1, 2) || !m.unresolved(2, 1) {
		t.Fatal("a pair with one side off still collides")
	}
	m.resolveFriendly(2, true)
	if m.unresolved(1, 2) {
		t.Fatal("after the end the pair does not collide")
	}
}
