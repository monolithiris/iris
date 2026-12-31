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

// A login that replaces a searching session (signed in elsewhere, or the game's reconnect before the old link drops)
// ends the search, as a logout does. Before, the old session's logout skipped the account, so the ticket stayed: the
// player searched with no queue on screen and could not leave it.
func TestAReplacingLoginEndsTheSearch(t *testing.T) {
	for _, party := range []bool{false, true} {
		name := "alone"
		if party {
			name = "in a party"
		}
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
			a := f.login("Alpha")
			want := 1
			var b *player
			if party {
				b = f.login("Bravo")
				f.join(a, b)
				want = 2
			}
			a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
			a.Expect(jamgroups.Queue, 44201)
			testutil.WaitFor(t, "the search", func() bool { return f.mm.Waiting() == want })

			old := f.h.Server.SessionOf(a.account.ID)
			f.h.Login("Alpha")
			testutil.WaitFor(t, "the new login", func() bool {
				s := f.h.Server.SessionOf(a.account.ID)
				return s != nil && s.LoggedIn() && s != old
			})
			if n := f.mm.Waiting(); n != 0 {
				t.Fatalf("after the replacing login %d player(s) still search", n)
			}
			if b != nil { // the other member's screen drops the queue too
				b.Expect(jamgroups.Queue, 44202)
			}
		})
	}
}
