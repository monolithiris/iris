// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/script/driver"
)

// Catches: an AI's press of a move key (0x0C83 n4, n7..n13: FORWARD 7, BACK 8, LEFT 9, RIGHT 10) pressing nothing: no command bit or
// action byte names those buttons, so the unstick's answer never moved a pawn. Each is full throttle its way (driver.MoveKeysThrottle).
func TestAnAIsMoveKeysAreItsThrottle(t *testing.T) {
	for _, tc := range []struct {
		keys           []int
		forward, right int
		ok             bool
	}{
		{[]int{7}, 127, 0, true}, {[]int{8, 9}, -127, -127, true}, {[]int{7, 10}, 127, 127, true}, {[]int{20, 31}, 0, 0, false}, {nil, 0, 0, false},
	} {
		if f, r, ok := driver.MoveKeysThrottle(tc.keys); f != tc.forward || r != tc.right || ok != tc.ok {
			t.Errorf("keys %v: (%d, %d, %v), want (%d, %d, %v)", tc.keys, f, r, ok, tc.forward, tc.right, tc.ok)
		}
	}
}
