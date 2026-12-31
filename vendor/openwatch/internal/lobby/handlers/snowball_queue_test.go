// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"testing"

	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

func TestSnowballDeathmatchQueueStartsWithTwoAndKeepsEightSeats(t *testing.T) {
	t.Parallel()
	const card = 0x0630000000000107
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	key := lobbytest.QueueKey(card)
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": key})
	a.Expect(jamgroups.Queue, 44201)
	testutil.WaitFor(t, "Alpha searching Snowball Deathmatch", func() bool {
		return f.mm.Queued()[a.account.ID] == card
	})
	b.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": key})
	a.Expect(jamgroups.Handoff, 20600)
	b.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	if match != matchOf(f, b) {
		t.Fatal("players got separate matches")
	}
	if spec, ok := f.h.Game.MatchSpec(match); !ok || !spec.FreeForAll || spec.TeamSizes != [2]int{8, 0} {
		t.Fatalf("Snowball Deathmatch spec = %+v, want eight FFA seats", spec)
	}
}
