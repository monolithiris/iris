// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"strings"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// Catches: a role queue group with more players locked to one role than a team takes (three tank-only players) searching
// forever: no team ever fits it, so it waited with no word, on a full start and, with the role slots kept, on a short
// start too (#239 review). It is refused at once and told why; a group of three that can fit (two tanks and a damage)
// still searches.
func TestARoleQueueGroupThatFitsNoTeamIsToldWhy(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name    string
		picks   [3][]any
		refused bool
	}{
		{"three tanks", [3][]any{{uint64(2)}, {uint64(2)}, {uint64(2)}}, true},
		{"two tanks and a flex", [3][]any{{uint64(2)}, {uint64(2)}, {uint64(2), uint64(1)}}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, matchmaker.Settings{MinimumPlayers: 4})
			a, b, d := f.login("Alpha"), f.login("Bravo"), f.login("Delta")
			f.join(a, b)
			a.Send(jamgroups.PartyOut, 22102, jamcodec.Message{"+0x78": id16(d.account)})
			d.Expect(jamgroups.Party, 20704)
			d.Send(jamgroups.PartyOut, 22108, jamcodec.Message{"+0x78": id16(a.account)})
			testutil.WaitFor(t, "the party of three", func() bool { return f.members(a.account) == 3 })
			a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(guidname.CardQuickPlay)})
			members := []*player{a, b, d}
			for _, p := range members {
				p.Expect(jamgroups.QueueWaits, 56200)
			}
			for i, p := range members {
				p.Send(jamgroups.Matchmake, 44103, jamcodec.Message{"+0x78": c.picks[i]})
			}
			if !c.refused {
				testutil.WaitFor(t, "the group searching", func() bool { return f.mm.Queued()[a.account.ID] == guidname.CardQuickPlay })
				return
			}
			for _, p := range members {
				if text := jamcodec.StringAt(p.Expect(jamgroups.ChatIn, 20400).Value, "+0x100"); !strings.Contains(text, "2 of each") {
					t.Errorf("refused group told %q, want the reason", text)
				}
				p.Expect(jamgroups.Queue, 44202)
			}
			if _, searching := f.mm.Queued()[a.account.ID]; searching {
				t.Error("the refused group still searches")
			}
		})
	}
}
