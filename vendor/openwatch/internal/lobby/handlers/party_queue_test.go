// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"testing"

	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

func TestAMemberWhoDisconnectsClosesTheRoleCheckAndRefundsPasses(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.join(a, b)
	s := f.h.Server
	pool := content.Pools[0].Key
	s.LockState()
	content.ChangePasses(b.account.Profile, pool, 1)
	s.UnlockState()
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(guidname.CardQuickPlay)})
	b.Expect(jamgroups.QueueWaits, 56200)
	a.Send(jamgroups.Matchmake, 44103, jamcodec.Message{"+0x78": []any{uint64(2)}})
	settled(a)
	b.Send(jamgroups.Matchmake, 44103, jamcodec.Message{"+0x78": []any{uint64(1)}})
	b.Send(jamgroups.Matchmake, 44106, jamcodec.Message{"+0x78": []any{uint64(1)}})
	b.Expect(jamgroups.Passes, 58501)
	if p := f.profile(b); content.PassCount(&p, pool) != 0 {
		t.Fatal("Bravo's pass was not spent before the disconnect")
	}
	b.Flush()
	a.Close()
	testutil.WaitFor(t, "Alpha's party to lose its disconnected member", func() bool { return f.members(b.account) == 1 })
	got := b.Flush()
	if n := len(messagesOf(got, jamgroups.Queue, 44202)); n != 1 {
		t.Errorf("remaining member received %d queue exits, want 1", n)
	}
	if p := f.profile(b); content.PassCount(&p, pool) != 1 {
		t.Error("remaining member's pass was not refunded")
	}
	for _, party := range messagesOf(got, jamgroups.Party, 20700) {
		if q := jamcodec.ListAt(jamcodec.MessageAt(party, "+0x78"), "+0x18"); len(q) != 0 {
			t.Errorf("party still displays a role check after the disconnect: %v", q)
		}
	}
}

// A member who leaves a searching party, is removed from it or joins another group, or a new member who joins it, ends the
// party's search, and both clients drop their queue entry (44202). The ticket keeps the members it had at the search: before, the leaver stayed
// in it, could search again alone, and got two seats in one match.
func TestAMemberWhoLeavesASearchingPartyEndsItsSearch(t *testing.T) {
	for _, how := range []string{"leave", "kick", "another invite", "a new member"} {
		t.Run(how, func(t *testing.T) {
			f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
			a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
			f.join(a, b)
			a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
			b.Expect(jamgroups.Queue, 44201)
			testutil.WaitFor(t, "the party searches", func() bool { return f.mm.Waiting() == 2 })
			switch how {
			case "leave":
				b.Send(jamgroups.PartyOut, 22107, jamcodec.Message{})
			case "kick":
				a.Send(jamgroups.PartyOut, 22105, jamcodec.Message{"+0x78": id16(b.account)})
			case "another invite":
				c.Send(jamgroups.PartyOut, 22102, jamcodec.Message{"+0x78": id16(b.account)})
				b.Expect(jamgroups.Party, 20704)
				b.Send(jamgroups.PartyOut, 22108, jamcodec.Message{"+0x78": id16(c.account)})
			case "a new member":
				a.Send(jamgroups.PartyOut, 22102, jamcodec.Message{"+0x78": id16(c.account)})
				c.Expect(jamgroups.Party, 20704)
				c.Send(jamgroups.PartyOut, 22108, jamcodec.Message{"+0x78": id16(a.account)})
			}
			want := 1
			if how == "a new member" {
				want = 3
			}
			testutil.WaitFor(t, "the party's members change", func() bool { return f.members(a.account) == want })
			a.Expect(jamgroups.Queue, 44202)
			b.Expect(jamgroups.Queue, 44202)
			if n := f.mm.Waiting(); n != 0 {
				t.Fatalf("%d players still search after the party changed (%s)", n, how)
			}
		})
	}
}
