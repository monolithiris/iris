// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// avoidMsg is the 22208 or 22209 of the menu of the account's player.
func avoidMsg(accountLo uint64) jamcodec.Message {
	return jamcodec.Message{"+0x78": content.AvoidEntry(accountLo)}
}

var meetings atomic.Int64

// meet has the players meet in a match, as the game server's Joined of both does.
func meet(f *fixture, players ...*accounts.Account) {
	f.t.Helper()
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	match := gamehost.MatchID{0xA0, meetings.Add(1)}
	for _, p := range players {
		handlers.GameJoined(f.h.Server, gamehost.Joined{Account: p.ID, Match: match, Team: 0})
	}
}

// avoidedIDs are the account ids of a 20821.
func avoidedIDs(m jamcodec.Message) []uint64 {
	var out []uint64
	for _, e := range jamcodec.ListAt(m, "+0x78") {
		out = append(out, jamcodec.UintAt(jamcodec.MessageAt(e.(jamcodec.Message), "+0x10"), "+0x0"))
	}
	return out
}

func expectAvoidUpdate(t *testing.T, p *player, confirm uint64) []uint64 {
	t.Helper()
	var confirmed uint64
	for {
		msg, ok := p.Next(time.Second)
		if !ok || msg.Err != nil {
			t.Fatalf("waiting for the avoid update: %v", msg.Err)
		}
		if msg.CRC == jamgroups.Lobby {
			switch msg.ID {
			case 20816, 20817:
				t.Fatalf("live avoid update changed Nearby Players with %d", msg.ID)
			case 20822:
				if confirmed != 0 {
					t.Fatal("duplicate avoid confirmation")
				}
				confirmed = jamcodec.UintAt(jamcodec.MessageAt(msg.Value, "+0x78"), "+0x0")
			case 20821:
				if confirmed != confirm {
					t.Fatalf("20822 confirmed %X, want %X", confirmed, confirm)
				}
				return avoidedIDs(msg.Value)
			}
		}
	}
}

func TestAvoidAsTeammateConfirmsAndListsThePlayer(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	meet(f, a.account, b.account)
	a.Flush()

	// A Nearby player already has a cached card from LAN discovery.
	a.Send(jamgroups.SocialOut, 22208, avoidMsg(b.account.ID))
	if got := expectAvoidUpdate(t, a, b.account.ID); len(got) != 1 || got[0] != b.account.ID {
		t.Fatalf("20821 after the avoid: %v, want Bravo", got)
	}
	a.Send(jamgroups.SocialOut, 22208, avoidMsg(b.account.ID))
	if got := expectAvoidUpdate(t, a, 0); len(got) != 1 || got[0] != b.account.ID {
		t.Fatalf("20821 after a second avoid: %v, want Bravo", got)
	}

	a.Close()
	a = f.login("Alpha")
	record := jamcodec.MessageAt(a.Expect(jamgroups.Lobby, 20816).Value, "+0x78")
	if jamcodec.UintAt(jamcodec.MessageAt(record, "+0x10"), "+0x0") != b.account.ID || jamcodec.StringAt(record, "+0x40") != b.account.BattleTag() {
		t.Fatalf("20816 at the next login: %v, want Bravo's record", record)
	}
	next, ok := a.Next(time.Second)
	if !ok || next.Err != nil || next.CRC != jamgroups.Lobby || next.ID != 20817 ||
		jamcodec.UintAt(jamcodec.MessageAt(next.Value, "+0x78"), "+0x0") != b.account.ID {
		t.Fatalf("after caching Bravo at login: %v, want 20817 for Bravo", next)
	}
	if got := expectAvoidUpdate(t, a, 0); len(got) != 1 || got[0] != b.account.ID {
		t.Fatalf("20821 at the next login: %v, want Bravo", got)
	}
	a.Send(jamgroups.SocialOut, 22209, avoidMsg(b.account.ID))
	if got := expectAvoidUpdate(t, a, 0); len(got) != 0 {
		t.Fatalf("20821 after the second click: %v, want none", got)
	}
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	if a.account.Profile.Avoiding(b.account.ID, time.Now()) {
		t.Fatal("the profile still avoids Bravo")
	}
}

func TestAvoidAndUnavoidARecentPlayer(t *testing.T) {
	f, _ := newReplayFixture(t)
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	meet(f, a.account, b.account, c.account)
	a.Flush()
	a.Send(jamgroups.SocialOut, 22208, avoidMsg(c.account.ID))
	if got := expectAvoidUpdate(t, a, c.account.ID); len(got) != 1 || got[0] != c.account.ID {
		t.Fatalf("20821 after avoiding Charlie: %v, want Charlie", got)
	}
	saveReplay(f, a, b)
	a.Close()
	b.Close()
	testutil.WaitFor(t, "both match connections closed", func() bool {
		return f.h.Server.SessionOf(a.account.ID) == nil && f.h.Server.SessionOf(b.account.ID) == nil
	})

	a = f.login("Alpha")
	row := a.Expect(jamgroups.Replays, 51800).Value
	peer := jamcodec.ListAt(row, "+0xD8")[1].(jamcodec.Message)
	card := jamcodec.MessageAt(peer, "+0x0")
	targetID := jamcodec.UintAt(jamcodec.MessageAt(card, "+0x0"), "+0x0")
	if targetID != b.account.ID {
		t.Fatalf("51800 player id: %X, want Bravo's %X", targetID, b.account.ID)
	}
	a.Flush()

	a.Send(jamgroups.SocialOut, 22208, avoidMsg(targetID))
	if got := expectAvoidUpdate(t, a, targetID); len(got) != 2 || got[0] != c.account.ID || got[1] != targetID {
		t.Fatalf("20821 after avoiding a recent player: %v, want Charlie and Bravo", got)
	}
	a.Send(jamgroups.SocialOut, 22209, avoidMsg(targetID))
	if got := expectAvoidUpdate(t, a, 0); len(got) != 1 || got[0] != c.account.ID {
		t.Fatalf("20821 after unavoiding a recent player: %v, want Charlie", got)
	}
}

// refusal is the 20803 code the player gets next.
func refusal(t *testing.T, p *player) uint64 {
	t.Helper()
	return jamcodec.UintAt(p.Expect(jamgroups.Lobby, 20803).Value, "+0x78")
}

// A friend is refused with 113, a fourth player with 114 (the client's text names 3), and the player's own record, the bot
// and an unknown id with 115; nothing refused is kept.
func TestAvoidRefusesFriendsAFourthPlayerAndNonPlayers(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	friend := f.login("Friend")
	f.h.Server.LockState()
	a.account.Profile.Friends = append(a.account.Profile.Friends, "Friend")
	f.h.Server.UnlockState()
	meet(f, a.account, friend.account)
	a.Send(jamgroups.SocialOut, 22208, avoidMsg(friend.account.ID))
	if code := refusal(t, a); code != 113 {
		t.Fatalf("a friend: %d, want 113", code)
	}
	for _, id := range []uint64{a.account.ID, accounts.ID(accounts.BotName), 0x1234} {
		a.Send(jamgroups.SocialOut, 22208, avoidMsg(id))
		if code := refusal(t, a); code != 115 {
			t.Fatalf("id %X: %d, want 115", id, code)
		}
	}
	for _, name := range []string{"B1", "B2", "B3"} {
		b := f.login(name)
		meet(f, a.account, b.account)
		a.Send(jamgroups.SocialOut, 22208, avoidMsg(b.account.ID))
		a.Expect(jamgroups.Lobby, 20822)
	}
	b4 := f.login("B4")
	meet(f, a.account, b4.account)
	a.Send(jamgroups.SocialOut, 22208, avoidMsg(b4.account.ID))
	if code := refusal(t, a); code != 114 {
		t.Fatalf("a fourth: %d, want 114", code)
	}
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	if got := a.account.Profile.ActiveAvoids(time.Now()); len(got) != 3 {
		t.Fatalf("avoids kept: %v, want B1 to B3", got)
	}
}

// A player the sender never met in a match is refused with 115 and nothing is kept: no avoid and no count toward the
// avoided player's letter. After one match together the avoid is taken.
func TestOnlyAPlayerMetInAMatchCanBeAvoided(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	a.Send(jamgroups.SocialOut, 22208, avoidMsg(b.account.ID))
	if code := refusal(t, a); code != 115 {
		t.Fatalf("a player never met: %d, want 115", code)
	}
	f.h.Server.LockState()
	if len(a.account.Profile.Avoids) != 0 || len(b.account.Profile.AvoidedBy) != 0 {
		t.Fatalf("kept after the refusal: avoids %v, avoided by %v", a.account.Profile.Avoids, b.account.Profile.AvoidedBy)
	}
	f.h.Server.UnlockState()
	meet(f, a.account, b.account)
	a.Send(jamgroups.SocialOut, 22208, avoidMsg(b.account.ID))
	a.Expect(jamgroups.Lobby, 20822)
}

// The fifth different player who avoids one player within seven days gives that player the client's avoid letter (type 6),
// once; four do not, and one avoider who takes its avoid back and avoids again counts once.
func TestTheFifthAvoiderGivesTheAvoidLetter(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	target, err := f.h.Registry.Get("Target")
	if err != nil {
		t.Fatal(err)
	}
	letters := func() []accounts.Letter {
		f.h.Server.LockState()
		defer f.h.Server.UnlockState()
		return append([]accounts.Letter(nil), target.Profile.Letters...)
	}
	first := f.login("A1")
	meet(f, target, first.account)
	first.Send(jamgroups.SocialOut, 22208, avoidMsg(target.ID))
	first.Expect(jamgroups.Lobby, 20822)
	first.Send(jamgroups.SocialOut, 22209, avoidMsg(target.ID))
	first.Expect(jamgroups.Lobby, 20821)
	first.Send(jamgroups.SocialOut, 22208, avoidMsg(target.ID))
	first.Expect(jamgroups.Lobby, 20822)
	for _, name := range []string{"A2", "A3", "A4"} {
		p := f.login(name)
		meet(f, target, p.account)
		p.Send(jamgroups.SocialOut, 22208, avoidMsg(target.ID))
		p.Expect(jamgroups.Lobby, 20822)
	}
	if got := letters(); len(got) != 0 {
		t.Fatalf("letters after four avoiders: %v", got)
	}
	p := f.login("A5")
	meet(f, target, p.account)
	p.Send(jamgroups.SocialOut, 22208, avoidMsg(target.ID))
	p.Expect(jamgroups.Lobby, 20822)
	testutil.WaitFor(t, "the avoid letter", func() bool { return len(letters()) == 1 })
	if got := letters(); got[0].Type != 6 {
		t.Fatalf("letter %v, want type 6", got)
	}
	p = f.login("A6")
	meet(f, target, p.account)
	p.Send(jamgroups.SocialOut, 22208, avoidMsg(target.ID))
	p.Expect(jamgroups.Lobby, 20822)
	if got := letters(); len(got) != 1 {
		t.Fatalf("letters after a sixth avoider: %v, want one", got)
	}
}

// Catches: a spectator counted as met. A player who only watched a match cannot avoid its players, nor they him.
func TestASpectatorMeetsNoOne(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.h.Server.LockState()
	match := gamehost.MatchID{0xB0, meetings.Add(1)}
	handlers.GameJoined(f.h.Server, gamehost.Joined{Account: a.account.ID, Match: match, Team: 0})
	handlers.GameJoined(f.h.Server, gamehost.Joined{Account: b.account.ID, Match: match, Team: gamehost.SpectatorTeam})
	f.h.Server.UnlockState()
	a.Send(jamgroups.SocialOut, 22208, avoidMsg(b.account.ID))
	if code := refusal(t, a); code != 115 {
		t.Fatalf("avoid of a spectator: %d, want 115", code)
	}
	b.Send(jamgroups.SocialOut, 22208, avoidMsg(a.account.ID))
	if code := refusal(t, b); code != 115 {
		t.Fatalf("a spectator's avoid: %d, want 115", code)
	}
}

// Catches: the avoid list making a removed account again. The avoided player's profile is removed; the avoider's next
// login sends the list with no record for it and no new profile file.
func TestTheAvoidListMakesNoRemovedAccount(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	meet(f, a.account, b.account)
	a.Send(jamgroups.SocialOut, 22208, avoidMsg(b.account.ID))
	a.Expect(jamgroups.Lobby, 20822)
	b.Close()
	a.Close()
	f.h.Server.LockState()
	if _, err := f.h.Registry.Remove("Bravo", time.Now()); err != nil {
		t.Fatal(err)
	}
	f.h.Server.UnlockState()
	a = f.login("Alpha")
	got := a.Collect(500 * time.Millisecond)
	if records := messagesOf(got, jamgroups.Lobby, 20816); len(records) != 0 {
		t.Fatalf("records of a removed account: %v", records)
	}
	for _, name := range f.h.Registry.AllSaved() {
		if accounts.SameName(name, "Bravo") {
			t.Fatal("the removed account was made again")
		}
	}
}
