// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"bytes"
	"encoding/binary"
	"strings"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/bnet/protocol"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

func TestFriendsReceiveEveryDropdownStatus(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	host, viewer := f.login("Alpha"), f.login("Bravo")
	f.h.Server.LockState()
	host.account.Profile.Friends = []string{viewer.account.Name}
	viewer.account.Profile.Friends = []string{host.account.Name}
	f.h.Server.UnlockState()
	viewer.Flush()
	host.Flush()

	for _, status := range []int{content.StatusAway, content.StatusBusy, content.StatusOffline, content.StatusOnline} {
		host.Send(jamgroups.FriendsOut, 27011, jamcodec.Message{"+0x78": uint64(status)})
		own := host.Expect(jamgroups.Friends, 27113).Value
		friend := viewer.Expect(jamgroups.Friends, 27113).Value
		checkStatusField(t, own, host.account.ID, 1, 7, status == content.StatusAway)
		checkStatusField(t, own, host.account.ID, 1, 11, status == content.StatusBusy)
		checkStatusField(t, own, host.account.ID, 1, 12, status == content.StatusOffline)
		checkStatusField(t, friend, host.account.ID, 1, 7, status == content.StatusAway)
		checkStatusField(t, friend, host.account.ID, 1, 11, status == content.StatusBusy)
		checkStatusField(t, friend, host.account.ID^content.ProAccountBits, 2, 1, status != content.StatusOffline)
	}
}

func checkStatusField(t *testing.T, update jamcodec.Message, account uint64, group, field byte, want bool) {
	t.Helper()
	key := []byte{0x08, 0xCE, 0x84, 0x01, 0x10, group, 0x18, field, 0x20, 0x00}
	for _, raw := range jamcodec.ListAt(update, "+0x78") {
		record, _ := raw.(jamcodec.Message)
		if jamcodec.UintAt(jamcodec.MessageAt(record, "+0x0"), "+0x0") != account {
			continue
		}
		for _, raw := range jamcodec.ListAt(record, "+0x20") {
			entry, _ := raw.(jamcodec.Message)
			if !bytes.Equal(jamcodec.BytesAt(entry, "+0x8"), key) {
				continue
			}
			value := jamcodec.BytesAt(entry, "+0x30")
			var encoded byte
			if want {
				encoded = 1
			}
			if !bytes.Equal(value, []byte{protocol.VariantV1BoolValue << 3, encoded}) {
				t.Fatalf("presence field %d/%d = %x, want %v", group, field, value, want)
			}
			return
		}
	}
	t.Fatalf("missing presence field %d/%d for %x", group, field, account)
}

func TestAppearingOfflineRefreshesFriendCards(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	host, viewer := f.login("Alpha"), f.login("Bravo")
	f.h.Server.LockState()
	host.account.Profile.Friends = []string{viewer.account.Name}
	viewer.account.Profile.Friends = []string{host.account.Name}
	f.h.Server.UnlockState()
	_ = viewer.Flush()

	host.Send(jamgroups.FriendsOut, 27011, jamcodec.Message{"+0x78": uint64(4)})
	settled(host)
	cards := messagesOf(viewer.Flush(), jamgroups.Lobby, 20809)
	if len(cards) != 1 || len(jamcodec.ListAt(cards[0], "+0x78")) != 0 {
		t.Fatalf("friend cards on appear offline = %v, want one empty update", cards)
	}

	host.Send(jamgroups.FriendsOut, 27011, jamcodec.Message{"+0x78": uint64(1)})
	settled(host)
	cards = messagesOf(viewer.Flush(), jamgroups.Lobby, 20809)
	if len(cards) != 1 || len(jamcodec.ListAt(cards[0], "+0x78")) != 1 {
		t.Fatalf("friend cards on return online = %v, want one card in the update", cards)
	}
}

func TestAppearingOfflineKeepsLastOnlineOnDisconnect(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	host, viewer := f.login("Alpha"), f.login("Bravo")
	f.h.Server.LockState()
	host.account.Profile.Friends = []string{viewer.account.Name}
	viewer.account.Profile.Friends = []string{host.account.Name}
	host.account.Profile.LastOnline = f.h.Server.Now().Add(-1 * time.Hour).Unix()
	f.h.Server.UnlockState()

	host.Send(jamgroups.FriendsOut, 27011, jamcodec.Message{"+0x78": uint64(4)})
	settled(host)
	present := friendLastOnline(t, viewer.Expect(jamgroups.Friends, 27113).Value)
	session := f.h.Server.SessionOf(host.account.ID)
	host.Close()
	testutil.WaitFor(t, "the host logged out", func() bool { return !session.LoggedIn() })
	after := friendLastOnline(t, viewer.Expect(jamgroups.Friends, 27113).Value)
	if after != present {
		t.Fatalf("hidden disconnect changed last online from %d to %d", present, after)
	}
}

func friendLastOnline(t *testing.T, update jamcodec.Message) uint64 {
	t.Helper()
	key := []byte{0x08, 0xCE, 0x84, 0x01, 0x10, 0x01, 0x18, 0x06, 0x20, 0x00}
	for _, raw := range jamcodec.ListAt(update, "+0x78") {
		record, _ := raw.(jamcodec.Message)
		for _, raw := range jamcodec.ListAt(record, "+0x20") {
			field, _ := raw.(jamcodec.Message)
			if bytes.Equal(jamcodec.BytesAt(field, "+0x8"), key) {
				value := jamcodec.BytesAt(field, "+0x30")
				if len(value) > 1 && value[0] == 0x18 {
					if micros, n := binary.Uvarint(value[1:]); n == len(value)-1 {
						return micros
					}
				}
			}
		}
	}
	t.Fatal("presence update has no last-online time")
	return 0
}

func TestFriendGameMetadataTracksMatchAndVisibility(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	host, viewer, stranger := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	f.h.Server.LockState()
	host.account.Profile.Friends = []string{viewer.account.Name}
	viewer.account.Profile.Friends = []string{host.account.Name}
	f.h.Server.UnlockState()
	createRoom(host, "Alpha's Game")
	host.Expect(jamgroups.MatchLobby, 53002)
	host.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	host.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, host)
	for _, update := range messagesOf(viewer.Flush(), jamgroups.PlatformFriends, 31801) {
		if len(jamcodec.ListAt(update, "+0x78")) != 0 {
			t.Fatal("advertised a match before the target connected")
		}
	}
	viewer.Send(jamgroups.BrowserOut, 40703, jamcodec.Message{})
	listed := jamcodec.ListAt(viewer.Expect(jamgroups.GameBrowser, 40603).Value, "+0x88")
	if len(listed) != 1 {
		t.Fatalf("public room browser entries = %v, want one", listed)
	}
	browserEntry, _ := listed[0].(jamcodec.Message)
	browserRoom := jamcodec.MessageAt(browserEntry, "+0x0")
	browserPair := jamcodec.MessageAt(browserRoom, "+0xA8")

	f.h.Game.Connect(host.account.ID)
	f.h.Server.LockState()
	handlers.GameJoined(f.h.Server, joinedOf(f, host.account.ID, match))
	f.h.Server.UnlockState()
	updates := messagesOf(viewer.Flush(), jamgroups.PlatformFriends, 31801)
	if len(updates) == 0 {
		t.Fatal("joining a match sent no friend game metadata")
	}
	var advertised jamcodec.Message
	for _, update := range updates {
		if entries := jamcodec.ListAt(update, "+0x78"); len(entries) == 1 {
			advertised, _ = entries[0].(jamcodec.Message)
		}
	}
	if advertised == nil {
		t.Fatal("joining a match sent no platform friend entry")
	}
	id := jamcodec.MessageAt(jamcodec.MessageAt(advertised, "+0x130"), "+0x0")
	if got := jamcodec.UintAt(id, "+0x0"); got != host.account.ID {
		t.Fatalf("platform friend ID = %x, want %x", got, host.account.ID)
	}
	descriptor := jamcodec.MessageAt(advertised, "+0x0")
	room := f.room(host).ID
	lobbyID := jamcodec.ListAt(jamcodec.MessageAt(descriptor, "+0x18"), "+0x0")
	if len(lobbyID) != 2 || lobbyID[0] != room[0] || lobbyID[1] != room[1] {
		t.Fatalf("advertised lobby = %v, want %v", lobbyID, room)
	}
	actionPair := jamcodec.MessageAt(descriptor, "+0x28")
	for _, field := range []string{"+0x0", "+0x8"} {
		if got, want := jamcodec.UintAt(actionPair, field), jamcodec.UintAt(browserPair, field); got != want {
			t.Fatalf("friend action pair %s = %x, custom browser pair = %x", field, got, want)
		}
	}
	if got := messagesOf(stranger.Flush(), jamgroups.PlatformFriends, 31801); len(got) != 0 {
		t.Fatalf("non-friend got platform friend updates: %d", len(got))
	}
	viewer = f.login(viewer.account.Name)
	if !platformFriendAdvertised(messagesOf(viewer.Flush(), jamgroups.PlatformFriends, 31801), host.account.ID) {
		t.Fatal("signing in while a friend was playing sent no platform friend entry")
	}

	host.Send(jamgroups.FriendsOut, 27011, jamcodec.Message{"+0x78": uint64(4)})
	settled(host)
	if !platformFriendRemoved(messagesOf(viewer.Flush(), jamgroups.PlatformFriends, 31801), host.account.ID) {
		t.Fatal("appearing offline did not withdraw the platform friend entry")
	}
	host.Send(jamgroups.FriendsOut, 27011, jamcodec.Message{"+0x78": uint64(1)})
	settled(host)
	if !platformFriendAdvertised(messagesOf(viewer.Flush(), jamgroups.PlatformFriends, 31801), host.account.ID) {
		t.Fatal("returning online did not restore the platform friend entry")
	}

	setFriendTestRoomPrivacy(f, host, false)
	if !platformFriendRemoved(messagesOf(viewer.Flush(), jamgroups.PlatformFriends, 31801), host.account.ID) {
		t.Fatal("making the room invite-only did not withdraw its platform friend entry")
	}

	setFriendTestRoomPrivacy(f, host, true)
	_ = viewer.Flush()
	f.h.Server.LockState()
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: host.account.ID, Match: match})
	f.h.Server.UnlockState()
	if !platformFriendRemoved(messagesOf(viewer.Flush(), jamgroups.PlatformFriends, 31801), host.account.ID) {
		t.Fatal("leaving the match did not withdraw the platform friend entry")
	}
}

func TestReturningToTheCustomLobbyWithdrawsFriendGameMetadata(t *testing.T) {
	_, host, viewer, _ := friendCustomMatch(t)
	host.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(4)})
	settled(host)
	if !platformFriendRemoved(messagesOf(viewer.Flush(), jamgroups.PlatformFriends, 31801), host.account.ID) {
		t.Fatal("returning to the custom lobby left the old match advertised")
	}
}

func TestIgnoringAFriendWithdrawsFriendGameMetadata(t *testing.T) {
	_, host, viewer, _ := friendCustomMatch(t)
	viewer.Send(jamgroups.FriendsOut, 27007, jamcodec.Message{"+0x78": id16(host.account)})
	if !platformFriendRemoved(messagesOf(viewer.Flush(), jamgroups.PlatformFriends, 31801), host.account.ID) {
		t.Fatal("ignoring a friend left the friend's match advertised")
	}
	viewer.Send(jamgroups.FriendsOut, 27008, jamcodec.Message{"+0x78": id16(host.account)})
	// Flush itself is ordered after both viewer requests and keeps their platform updates.
	if !platformFriendAdvertised(messagesOf(viewer.Flush(), jamgroups.PlatformFriends, 31801), host.account.ID) {
		t.Fatal("removing the ignore did not restore the friend's match")
	}
}

func TestRoomInviteOnlyAdvertisesMatchWhileInviteIsActive(t *testing.T) {
	f, host, viewer, _ := friendCustomMatch(t)
	setFriendTestRoomPrivacy(f, host, false)
	_ = viewer.Flush()
	host.Send(jamgroups.GameRequest, 24001, jamcodec.Message{"+0x78": id16(viewer.account)})
	settled(host)
	invitedPackets := viewer.Flush()
	invites := messagesOf(invitedPackets, jamgroups.CustomGames, 23302)
	if len(invites) != 1 {
		t.Fatalf("got %d custom room invites, want one", len(invites))
	}
	if !platformFriendAdvertised(messagesOf(invitedPackets, jamgroups.PlatformFriends, 31801), host.account.ID) {
		t.Fatal("the invited friend got no platform friend entry")
	}
	viewer.Send(jamgroups.GameRequest, 24007, jamcodec.Message{"+0x78": invites[0]["+0xE0"]})
	if !platformFriendRemoved(messagesOf(viewer.Flush(), jamgroups.PlatformFriends, 31801), host.account.ID) {
		t.Fatal("declining the invite left the private match advertised")
	}
}

func TestFriendUpdatesCheckTheConnectedAccountName(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	host, viewer := f.login("Alpha"), f.login("Bravo")
	const connected, saved = "Watche4b0741c7a8", "Watchfef6b703efe"
	other := f.login(connected)
	if accounts.ID(saved) != other.account.ID {
		t.Fatal("test names no longer share an account ID")
	}
	f.h.Server.LockState()
	host.account.Profile.Friends = []string{saved, strings.ToLower(viewer.account.Name)}
	f.h.Server.UnlockState()
	_ = other.Flush()
	_ = viewer.Flush()

	host.Send(jamgroups.FriendsOut, 27011, jamcodec.Message{"+0x78": uint64(2)})
	settled(host)
	if got := messagesOf(other.Flush(), jamgroups.Friends, 27113); len(got) != 0 {
		t.Fatalf("the unrelated account with the same ID got %d presence updates", len(got))
	}
	if got := messagesOf(viewer.Flush(), jamgroups.Friends, 27113); len(got) != 1 {
		t.Fatalf("the friend with different name casing got %d presence updates, want one", len(got))
	}
}

func TestRenamingACustomRoomDoesNotRefreshFriendGameAvailability(t *testing.T) {
	f, host, _, _ := friendCustomMatch(t)
	s := f.h.Server
	s.LockState()
	original := s.FriendGameDescriptor
	refreshes := 0
	s.FriendGameDescriptor = func(s *lobby.Server, viewer, target *accounts.Account) content.Message {
		refreshes++
		return original(s, viewer, target)
	}
	s.UnlockState()

	host.Send(jamgroups.GameRequest, 24019, jamcodec.Message{"+0x78": uint64(1), "+0x80": "Renamed"})
	settled(host)
	s.LockState()
	got := refreshes
	s.FriendGameDescriptor = original
	s.UnlockState()
	if got != 0 {
		t.Fatalf("renaming the room refreshed friend game availability %d times", got)
	}
}

func TestSpectatorDisconnectRestoresFriendSpectateAction(t *testing.T) {
	f, host, viewer, _ := friendCustomMatch(t)
	guest := f.login("Charlie")
	settings := roomSettingsOf(f, host)
	jamcodec.MessageAt(settings, "+0x1D0")["+0x8"] = uint64(1)
	host.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings})
	settled(host)
	_ = viewer.Flush()

	room := f.room(host).ID
	guest.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{
		"+0x78": jamcodec.Message{"+0x0": []any{room[0], room[1]}},
		"+0x98": int64(1), "+0x99": int64(2), "+0x9C": uint64(4), "+0xA0": int64(-1),
	})
	guest.Expect(jamgroups.Handoff, 20600)
	expectFriendSpectatorsFull(t, viewer, true)

	guest.Close()
	s := f.h.Server
	testutil.WaitFor(t, "the guest to leave the room", func() bool {
		s.LockState()
		defer s.UnlockState()
		return s.Social.GuestRoom(guest.account) == nil
	})
	expectFriendSpectatorsFull(t, viewer, false)
}

func expectFriendSpectatorsFull(t *testing.T, viewer *player, want bool) {
	t.Helper()
	updates := messagesOf(viewer.Flush(), jamgroups.PlatformFriends, 31801)
	for _, update := range updates {
		for _, raw := range jamcodec.ListAt(update, "+0x78") {
			entry := raw.(jamcodec.Message)
			if got, ok := jamcodec.MessageAt(entry, "+0x0")["+0x56"].(bool); ok && got == want {
				return
			}
		}
	}
	t.Fatalf("no friend game entry with spectators full = %t in %v", want, updates)
}

func platformFriendAdvertised(updates []jamcodec.Message, accountID uint64) bool {
	for _, update := range updates {
		for _, raw := range jamcodec.ListAt(update, "+0x78") {
			entry, _ := raw.(jamcodec.Message)
			id := jamcodec.MessageAt(jamcodec.MessageAt(entry, "+0x130"), "+0x0")
			if jamcodec.UintAt(id, "+0x0") == accountID {
				return true
			}
		}
	}
	return false
}

func setFriendTestRoomPrivacy(f *fixture, host *player, public bool) {
	f.t.Helper()
	f.h.Server.LockState()
	settings := jamcodec.Clone(f.h.Server.Social.PartyOf(host.account).Custom.Settings).(jamcodec.Message)
	f.h.Server.UnlockState()
	flags := jamcodec.MessageAt(settings, "+0xD8")
	flags["+0x49"], flags["+0x4A"], flags["+0x4D"] = public, public, public
	host.Send(jamgroups.GameRequest, 24008, jamcodec.Message{"+0x78": settings})
	settled(host)
}

func platformFriendRemoved(updates []jamcodec.Message, accountID uint64) bool {
	for _, update := range updates {
		for _, raw := range jamcodec.ListAt(update, "+0xA8") {
			id, _ := raw.(jamcodec.Message)
			if jamcodec.UintAt(id, "+0x0") == accountID {
				return true
			}
		}
	}
	return false
}
