// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript_test

import (
	"testing"

	"openwatch/internal/game/modescript"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/runtime"
)

// TestListControlledWalksPlayersWithBodies: the entity steps' walk keeps each entity with component 44 (Player) whose control
// slot names a body, the body whatever its state, in entity order; an entity without the
// component or with an empty slot is passed over. Catches: the dead body's player left out of the
// death camera's steps, or a body listed as a walk entity of its own.
func TestListControlledWalksPlayersWithBodies(t *testing.T) {
	facts := map[uint32]driver.EntityFacts{
		0x30:  {Player: true, Controlled: 0x300},  // a player whose body died: still its control slot's body
		0x10:  {Player: true, Controlled: 0x100},  // a living one
		0x20:  {Player: true},                     // before the first pick: no body
		0x300: {Word: 0x10, Owner: 0x30},          // the dead body itself has no component 44
		0x40:  {Player: false, Controlled: 0x400}, // no component 44
	}
	entities := func() []uint32 { return []uint32{0x30, 0x300, 0x20, 0x10, 0x40, 0x10} }
	got := modescript.ListControlledIn(entities, func(e uint32) (driver.EntityFacts, bool) { f, ok := facts[e]; return f, ok },
		&runtime.Instance{}, nil)
	want := []driver.Controlled{{Player: 0x10, Body: 0x100}, {Player: 0x30, Body: 0x300}}
	if len(got) != len(want) {
		t.Fatalf("walk = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("walk = %v, want %v", got, want)
		}
	}
}
