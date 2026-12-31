// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// Catches: the camera held by Echo's copy after Duplicate's view state ended, until its control state ends too (the copy is still
// the primary possessable): she looked out of the copy's body as it went.
func TestAViewNoStateHoldsIsThePlayersOwnBody(t *testing.T) {
	const body, duplicate = 0x101, 0x80000001
	p := &Player{m: &Match{}, bodyState: bodyState{body: body}}
	p.held = heldBodies{control: duplicate, primary: duplicate}
	if got, want := p.possessionSlots(), [3]uint32{duplicate, body, duplicate}; got != want {
		t.Errorf("controls, view and primary are %08X, want %08X", got, want)
	}
}
