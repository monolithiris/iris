// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package correction

import (
	"testing"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/collision"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/mover"
	"openwatch/internal/game/script/roles"
)

// TestATickSendsOnlyTheNewestFrameOfTheCommandsItRan: the owner's record of a tick is of the newest command frame not after
// the tick, so a frame whose command ran in the same tick as a later one never gets a record. That is the client's way: it
// keeps one server state of its body and its next
// tick compares only that frame's prediction, so a record of every frame would not be
// compared either.
func TestATickSendsOnlyTheNewestFrameOfTheCommandsItRan(t *testing.T) {
	t.Parallel()
	c := corrector("always")
	floor := collision.NewWorld([]collision.Triangle9{{-50, 0, -50, -50, 0, 50, 50, 0, 50}, {-50, 0, -50, 50, 0, 50, 50, 0, -50}}, nil, nil, "floor", nil)
	ms := mover.NewMovers(nil, mover.Config{Constants: clientconst.Default(), Roles: roles.Default()})
	p := &player{mover: ms.New([3]float64{}, 0, floor, mover.DefaultData(), 0x8)}
	var sent []int
	tick := func(tick int, frames ...uint32) {
		for _, f := range frames {
			p.mover.Step(commands.Command{Frame: f, Follows: f - 1}, 0.016, tick)
		}
		if u := c.OwnRecord(p, tick); u != nil {
			sent = append(sent, *u.Movement.Frame)
		}
	}
	tick(10, 10)
	tick(11)         // the client's next command is late
	tick(12, 11, 12) // and comes with the one after it
	tick(13, 13)
	if want := []int{10, 12, 13}; len(sent) != len(want) || sent[0] != want[0] || sent[1] != want[1] || sent[2] != want[2] {
		t.Fatalf("records of frames %v, want %v", sent, want)
	}
}
