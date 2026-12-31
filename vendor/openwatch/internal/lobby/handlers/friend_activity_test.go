// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"bytes"
	"strings"
	"testing"

	"openwatch/internal/content"
	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
)

func TestFriendActivityFollowsPartyAndPracticeRange(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.h.Server.LockState()
	f.h.Server.PresenceRoot = func(uint64) string { return "http://127.0.0.1:13728/" }
	a.account.Profile.Friends = []string{b.account.Name}
	b.account.Profile.Friends = []string{a.account.Name}
	f.h.Server.UnlockState()
	_ = b.Flush()
	f.join(a, b)
	expectFriendActivity(t, b, a, content.PresenceInGroup)
	for i, mode := range []uint64{guidname.ModePracticeRange, guidname.ModeRecorded} {
		match := gamehost.MatchID{1, int64(i + 2)}
		f.h.Server.LockState()
		handlers.GameJoined(f.h.Server, gamehost.Joined{Account: a.account.ID, Match: match, Map: guidname.MapPracticeRange, Mode: mode})
		f.h.Server.UnlockState()
		expectFriendActivity(t, b, a, content.PresencePracticeRange)
		f.h.Server.LockState()
		handlers.GameLeft(f.h.Server, gamehost.Left{Account: a.account.ID, Match: match})
		f.h.Server.UnlockState()
		expectFriendActivity(t, b, a, content.PresenceInGroup)
	}

	for i, tc := range []struct {
		mode, card uint64
		ranked     bool
		want       content.PresenceActivity
	}{
		{guidname.ModeTutorial, 0, false, content.PresenceTutorial},
		{guidname.ModeHybrid, 0, false, content.PresenceInMatch},
		{guidname.ModeSkirmish, 0, false, content.PresenceSkirmish},
		{guidname.ModeHybrid, guidname.CardQuickPlay, false, content.PresenceQuickPlay},
		{guidname.ModeHybrid, 0x06300000FFFFFFFE, false, content.PresenceQuickPlay},
		{guidname.ModeControl, guidname.CardCompetitiveSeason32, true, content.PresenceCompetitive},
		{guidname.ModeAssault, guidname.CardPlayVsAIAILevel1, false, content.PresenceVersusAI},
		{guidname.ModeControl, guidname.CardMysteryHeroes, false, content.PresenceArcade},
	} {
		match := gamehost.MatchID{1, int64(i + 4)}
		f.h.Server.LockState()
		handlers.GameJoined(f.h.Server, gamehost.Joined{
			Account: a.account.ID, Match: match, Mode: tc.mode, Card: tc.card, Ranked: tc.ranked,
		})
		f.h.Server.UnlockState()
		expectFriendActivity(t, b, a, tc.want)
		f.h.Server.LockState()
		handlers.GameLeft(f.h.Server, gamehost.Left{Account: a.account.ID, Match: match})
		f.h.Server.UnlockState()
		expectFriendActivity(t, b, a, content.PresenceInGroup)
	}
	if !strings.Contains(string(content.PresenceLabels("enUS")), `<e id="6">Quick Play: In Game</e>`) {
		t.Fatal("Quick Play's native activity key has no English label")
	}

	b.Send(jamgroups.PartyOut, 22107, jamcodec.Message{})
	expectFriendActivity(t, b, a, content.PresenceInMenus)

	const token uint64 = 0x123456780000005B
	b.Send(jamgroups.FriendsOut, 27003, jamcodec.Message{"+0x78": token, "+0x80": uint64(0x50726f), "+0x84": uint64(content.PresenceLabelStream), "+0x88": uint64(0x656e5553)})
	got := b.Expect(jamgroups.Friends, 27114).Value
	handle, _ := got["+0x88"].([]byte)
	if jamcodec.UintAt(got, "+0x78") != 0 || jamcodec.UintAt(got, "+0x80") != token ||
		!bytes.Contains(handle, []byte("http://127.0.0.1:13728/presence/enUS")) {
		t.Fatalf("localization response = %v", got)
	}
}

func TestFriendActivityFollowsCustomLobbyAndSpectatorSeat(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	host, viewer := f.login("Alpha"), f.login("Bravo")
	f.h.Server.LockState()
	f.h.Server.PresenceRoot = func(uint64) string { return "http://127.0.0.1:13728/" }
	host.account.Profile.Friends = []string{viewer.account.Name}
	viewer.account.Profile.Friends = []string{host.account.Name}
	f.h.Server.UnlockState()

	createRoom(host, "Custom room")
	host.Expect(jamgroups.MatchLobby, 53002)
	expectFriendActivity(t, viewer, host, content.PresenceCustomLobby)

	host.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	host.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, host)
	f.h.Game.Connect(host.account.ID)
	f.h.Server.LockState()
	handlers.GameJoined(f.h.Server, joinedOf(f, host.account.ID, match))
	f.h.Server.UnlockState()
	expectFriendActivity(t, viewer, host, content.PresenceCustomMatch)

	pushTeam(f, host.account.ID, match, gamehost.SpectatorTeam)
	expectFriendActivity(t, viewer, host, content.PresenceSpectating)
	pushTeam(f, host.account.ID, match, 0)
	expectFriendActivity(t, viewer, host, content.PresenceCustomMatch)

	f.h.Server.LockState()
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: host.account.ID, Match: match})
	f.h.Server.UnlockState()
	expectFriendActivity(t, viewer, host, content.PresenceCustomLobby)
	room := f.room(host).ID
	host.Send(jamgroups.MatchLobbyOut, 52902, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{room[0], room[1]}}})
	expectFriendActivity(t, viewer, host, content.PresenceInMenus)
}

func expectFriendActivity(t *testing.T, viewer, target *player, want content.PresenceActivity) {
	t.Helper()
	for range 24 {
		msg := viewer.Expect(jamgroups.Friends, 27113).Value
		for _, v := range jamcodec.ListAt(msg, "+0x78") {
			record := v.(jamcodec.Message)
			if jamcodec.UintAt(jamcodec.MessageAt(record, "+0x10"), "+0x0") != target.account.ID {
				continue
			}
			for _, v := range jamcodec.ListAt(record, "+0x20") {
				val, _ := v.(jamcodec.Message)["+0x30"].([]byte)
				if len(val) == 14 && val[0] == 0x3a && val[13] == byte(want) {
					return
				}
			}
		}
	}
	t.Fatalf("friend activity %d not received", want)
}
