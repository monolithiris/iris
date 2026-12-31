// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

// STUConfigVarGetPlayerAtSlot finds the participant whose filter team and slot byte (s8, as STUConfigVarGetEntitySlot reads it) are
// the asked ones and answers its id (entity +0xB0); none, or only a player who left: the null entity, known.
//
// Catches: the walk matching the team list's number instead of the filter word's team, the slot read unsigned, or a gone player.
func TestParticipantAtFindsThePlayerOfTheTeamSlot(t *testing.T) {
	t.Parallel()
	m := &Match{}
	a := &Player{m: m, team: 0, slot: 2, entity: 0x40}
	b := &Player{m: m, team: 1, slot: 2, entity: 0x41}
	gone := &Player{m: m, team: 1, slot: 3, entity: 0x42, gone: true}
	m.players = []*Player{a, b, gone}
	f := modeFacts{m}
	for _, c := range []struct {
		team, slot int
		want       uint32
	}{{0, 2, 0x40}, {1, 2, 0x41}, {1, 3, 0}, {2, 2, 0}} {
		if got, known := f.ParticipantAt(c.team, c.slot); !known || got != c.want {
			t.Errorf("team %d slot %d: %#x %v, want %#x", c.team, c.slot, got, known, c.want)
		}
	}
}
