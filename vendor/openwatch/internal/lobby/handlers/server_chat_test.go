// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"slices"
	"strings"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/game/guidname"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
)

func serverChatText(t *testing.T, line jamcodec.Message) string {
	t.Helper()
	channel := jamcodec.MessageAt(line, "+0x78")
	sender := jamcodec.MessageAt(jamcodec.MessageAt(line, "+0x90"), "+0x0")
	text, labeled := strings.CutPrefix(jamcodec.StringAt(line, "+0x100"), "Server: ")
	if jamcodec.UintAt(channel, "+0x10") != 2 || !labeled ||
		jamcodec.StringAt(sender, "+0x40") != "" || jamcodec.UintAt(jamcodec.MessageAt(sender, "+0x0"), "+0x0") != 0 {
		t.Fatalf("expected yellow server chat with no player sender, got %v", line)
	}
	return text
}

func TestVirtualBotIsNotListedAsAFriendAtLogin(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	state := a.Expect(jamgroups.Friends, 27100).Value
	if got := friendIDs(state, "+0x78"); len(got) != 0 {
		t.Fatalf("new account's friends = %v, want none", got)
	}
	if got := jamcodec.ListAt(a.Expect(jamgroups.Lobby, lobby.FriendCards).Value, "+0x78"); len(got) != 0 {
		t.Fatalf("new account's friend cards = %v, want none", got)
	}
}

func TestVirtualBotAcceptsFriendRequestsAndCanBeRemoved(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	bot := f.h.Registry.Bot
	add := jamcodec.Message{"+0x78": 1, "+0x80": 1, "+0x88": bot.BattleTag()}
	a.Send(jamgroups.FriendsOut, 27000, add)
	if got := jamcodec.UintAt(a.Expect(jamgroups.Friends, 27110).Value, "+0x80"); got != guidname.TextSent {
		t.Fatalf("friend request response = %X, want sent", got)
	}
	entry := jamcodec.MessageAt(a.Expect(jamgroups.Friends, 27105).Value, "+0x78")
	if got := friendIDs(jamcodec.Message{"+0x78": []any{entry}}, "+0x78"); len(got) != 1 || got[0][0] != bot.ID {
		t.Fatalf("added friend = %v, want the bot", got)
	}

	a.Send(jamgroups.FriendsOut, 27000, add)
	if got := jamcodec.UintAt(a.Expect(jamgroups.Friends, 27110).Value, "+0x80"); got != guidname.TextAlreadyFriends {
		t.Fatalf("repeated request response = %X, want already friends", got)
	}
	f.h.Server.LockState()
	saved, err := accounts.LoadOrCreate(a.account.Path, nil)
	untouched := len(bot.Profile.Friends) == 0 && len(bot.Profile.FriendRequests) == 0
	f.h.Server.UnlockState()
	if err != nil || !slices.Equal(saved.Friends, []string{bot.Name}) || !untouched {
		t.Fatalf("friendship was not saved solely on the player's profile (read error %v)", err)
	}

	a = f.login(a.account.Name)
	state := a.Expect(jamgroups.Friends, 27100).Value
	if got := friendIDs(state, "+0x78"); len(got) != 1 || got[0][0] != bot.ID {
		t.Fatalf("friends after signing in again = %v, want the bot", got)
	}
	a.Send(jamgroups.FriendsOut, 27002, jamcodec.Message{"+0x78": 2, "+0x80": id16(bot)})
	if got := jamcodec.UintAt(a.Expect(jamgroups.Friends, 27112).Value, "+0x80"); got != 0 {
		t.Fatalf("remove response = %d, want success", got)
	}
	a.Expect(jamgroups.Friends, 27106)
	a = f.login(a.account.Name)
	state = a.Expect(jamgroups.Friends, 27100).Value
	if got := friendIDs(state, "+0x78"); len(got) != 0 {
		t.Fatalf("friends after removal and signing in = %v, want none", got)
	}
}

func TestOldVirtualBotFriendRequestsStayHidden(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	account, err := f.h.Registry.Get("Alpha")
	if err != nil {
		t.Fatal(err)
	}
	account.Profile.FriendRequests = []string{"bot"}
	if err := account.Save(); err != nil {
		t.Fatal(err)
	}
	state := f.login("Alpha").Expect(jamgroups.Friends, 27100).Value
	if got := friendIDs(state, "+0x90"); len(got) != 0 {
		t.Fatalf("pending friend requests = %v, want none", got)
	}
}

func TestVirtualBotPartyGreetingComesFromServer(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	f.h.Server.LockState()
	a.account.Profile.BotChat = true
	f.h.Server.UnlockState()
	a.Send(jamgroups.PartyOut, 22102, jamcodec.Message{"+0x78": id16(f.h.Registry.Bot)})
	if got := serverChatText(t, a.Expect(jamgroups.ChatIn, 20400).Value); got != "Bot joined the group." {
		t.Fatalf("party greeting = %q", got)
	}
	if got := f.members(a.account); got != 2 {
		t.Fatalf("party has %d members, want Alpha and the bot", got)
	}
}

func TestVirtualBotWhisperReplyComesFromServer(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	f.h.Server.LockState()
	a.account.Profile.BotChat = true
	f.h.Server.UnlockState()
	a.Send(jamgroups.FriendsOut, 27004, jamcodec.Message{"+0x78": 1, "+0x80": id16(f.h.Registry.Bot), "+0xA0": "hello"})
	a.Expect(jamgroups.Friends, 27116)
	if got := serverChatText(t, a.Expect(jamgroups.ChatIn, 20400).Value); got != "Alpha, I hear you: hello" {
		t.Fatalf("whisper reply = %q", got)
	}
}
