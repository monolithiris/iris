// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"slices"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/content"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
	"openwatch/internal/voice"
)

// isSystemLine reports whether a 20400 is a line of the server's own with the text: channel type 1 and no sender (the
// decoder fills the member record left out with zeros), which the client shows in red without a name.
func isSystemLine(line jamcodec.Message, text string) bool {
	sender := jamcodec.MessageAt(jamcodec.MessageAt(line, "+0x90"), "+0x0")
	return jamcodec.StringAt(sender, "+0x40") == "" && jamcodec.UintAt(jamcodec.MessageAt(sender, "+0x0"), "+0x0") == 0 &&
		jamcodec.UintAt(jamcodec.MessageAt(line, "+0x78"), "+0x10") == services.ChannelSystem &&
		jamcodec.StringAt(line, "+0x100") == text
}

// Tell sends a logged-in player a line of the server's own, which the encoder takes; a player not in the lobby gets none.
func TestTellSendsALineOfTheServersOwn(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	f.h.Server.LockState()
	told, absent := f.h.Server.Tell(a.account.ID, "Server restarts in 5 minutes."), f.h.Server.Tell(a.account.ID+1, "nobody")
	f.h.Server.UnlockState()
	if !told || absent {
		t.Fatalf("told %v, told an absent account %v", told, absent)
	}
	if line := a.Expect(jamgroups.ChatIn, 20400).Value; !isSystemLine(line, "Server restarts in 5 minutes.") {
		t.Fatalf("the line is %v", line)
	}
}

// Notice sends a logged-in player a 42402 with the text, NoticeAll every logged-in player; an absent account gets none.
func TestNoticeShowsTheServersText(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	f.h.Server.LockState()
	shown, absent := f.h.Server.Notice(a.account.ID, "Server restarts in 5 minutes."), f.h.Server.Notice(b.account.ID+100, "nobody")
	f.h.Server.UnlockState()
	if !shown || absent {
		t.Fatalf("shown %v, shown to an absent account %v", shown, absent)
	}
	notice := func(p *player) string {
		t.Helper()
		return jamcodec.StringAt(p.Expect(0x5F8C3ADD, lobby.NoticeMessage).Value, "+0x78")
	}
	if got := notice(a); got != "Server restarts in 5 minutes." {
		t.Fatalf("the notice is %q", got)
	}
	f.h.Server.LockState()
	all := f.h.Server.NoticeAll("Maintenance at 03:00.")
	f.h.Server.UnlockState()
	if all != 2 {
		t.Fatalf("NoticeAll went to %d players, want 2", all)
	}
	if ga, gb := notice(a), notice(b); ga != "Maintenance at 03:00." || gb != ga {
		t.Fatalf("the notices are %q and %q", ga, gb)
	}
}

// silence silences the player until a Unix time, with a reason.
func silence(f *fixture, p *player, until int64, reason string) {
	f.t.Helper()
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	p.account.Profile.SilencedUntil, p.account.Profile.SilenceReason = until, reason
}

// toldSilence reports whether the player got a line of the server's own with the silence text since its last read.
func toldSilence(p *player, text string) bool {
	for _, got := range p.Collect(300 * time.Millisecond) {
		if got.CRC == jamgroups.ChatIn && got.ID == 20400 && isSystemLine(got.Value, text) {
			return true
		}
	}
	return false
}

// A silenced player's lines in General, its match's chat and its team's reach no one, and each is answered with the
// client's own silence sentence; its team voice channel is not signed. Its group's chat and voice stay.
func TestASilencedPlayersChatIsRefusedButInItsGroup(t *testing.T) {
	f := newVoiceFixture(t, true)
	a, b := f.login("Alpha"), f.login("Bravo")
	joinParty(f, a, b)
	silence(f, a, accounts.Forever, "")
	forever := "You have been silenced permanently due to repeated abusive chat or spam violations."

	a.Collect(200 * time.Millisecond)
	if teamLine(a, b, f.h.Server.Social.General, "in General") || !toldSilence(a, forever) {
		t.Fatal("General: the line reached Bravo, or Alpha was not told")
	}
	f.h.Server.LockState()
	group := f.h.Server.Social.PartyOf(a.account).ChatChannel()
	f.h.Server.UnlockState()
	if !teamLine(a, b, group, "in the group") {
		t.Fatal("the group's line did not reach Bravo")
	}

	practice(f, a, b)
	match := matchKey(matchOf(f, a))
	for _, p := range []*player{a, b} {
		chatsUntilHandoff(t, p)
	}
	team := services.TeamChannel(match, 0)
	matchChat := jamcodec.Message{"+0x0": jamcodec.ID16Hi(match[0], match[1]), "+0x10": services.ChannelMatch, "+0x14": 0}
	for _, channel := range []jamcodec.Message{team, matchChat} {
		if teamLine(a, b, channel, "in the match") || !toldSilence(a, forever) {
			t.Fatalf("channel type %v: the line reached Bravo, or Alpha was not told", channel["+0x10"])
		}
	}
	teamVoice := voice.ChatChannelName(team)
	if askChannel(a, 20, teamVoice) || !askChannel(b, 21, teamVoice) || !askChannel(a, 22, partyVoiceName(f, a)) {
		t.Fatal("the team voice was signed for the silenced player, or not for its teammate, or its group's was not")
	}
}

// A silence set while the player plays takes it out of its team's voice room on the built-in voice server at once, and
// tells it the reason; its teammate stays.
func TestASilenceTakesThePlayerOutOfItsTeamsVoiceRoom(t *testing.T) {
	f := newVoiceFixture(t, true)
	rooms := withRooms(f)
	a, b := f.login("Alpha"), f.login("Bravo")
	joinParty(f, a, b)
	practice(f, a, b)
	match := matchKey(matchOf(f, a))
	for _, p := range []*player{a, b} {
		chatsUntilHandoff(t, p)
	}
	silence(f, a, accounts.Forever, "cheating")
	f.h.Server.LockState()
	handlers.Silenced(f.h.Server, a.account)
	f.h.Server.UnlockState()
	team := services.TeamChannel(match, 0)
	if !rooms.has(a.account.ID, team) || !toldSilence(a, "Reason for your silence: cheating") {
		t.Fatal("the silenced player was not taken out of its team's voice room, or not told the reason")
	}
	if rooms.has(b.account.ID, team) {
		t.Fatal("its teammate was taken out too")
	}
}

// A silence mid-match takes the player out of its match's voice room too, where the room has Match Voice Chat on: the
// voice server would go on taking the match's join token it was given before, and it would talk to both teams.
func TestASilenceTakesThePlayerOutOfItsMatchsVoiceRoom(t *testing.T) {
	f := newVoiceFixture(t, true)
	rooms := withRooms(f)
	a, b := f.login("Alpha"), f.login("Bravo")
	host := inRoomMatch(f, true, a, b)
	host.seat(gamehost.LineupEntry{Account: a.account.ID, Team: 0}, gamehost.LineupEntry{Account: b.account.ID, Team: 1})
	silence(f, a, accounts.Forever, "cheating")
	f.h.Server.LockState()
	f.h.Server.Social.PartyOf(a.account).Custom.Settings["+0x1EC"] = false // turned off after the token was signed
	handlers.Silenced(f.h.Server, a.account)
	f.h.Server.UnlockState()
	if !rooms.has(a.account.ID, matchChat(host)) || !rooms.has(a.account.ID, teamChat(host, 0)) {
		t.Fatalf("the silenced player was not taken out of its match's and team's voice rooms: %v", rooms.left)
	}
	if rooms.has(b.account.ID, matchChat(host)) {
		t.Fatal("the other player was taken out too")
	}
}

// A silenced player's whisper reaches a friend and no one else; the refused one is answered with the silence sentence,
// its time left and the reason.
func TestASilencedPlayersWhisperReachesOnlyFriends(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	silence(f, a, f.h.Server.Now().Add(48*time.Hour).Unix(), "spam")
	f.h.Server.LockState()
	a.account.Profile.Friends = append(a.account.Profile.Friends, "Bravo")
	f.h.Server.UnlockState()
	whispered := func(to *player) bool {
		a.Send(jamgroups.FriendsOut, 27004, jamcodec.Message{"+0x78": uint64(1), "+0x80": id16(to.account), "+0xA0": "psst"})
		for _, got := range to.Collect(300 * time.Millisecond) {
			if got.CRC == jamgroups.Friends && got.ID == 27117 && jamcodec.StringAt(got.Value, "+0x88") == "psst" {
				return true
			}
		}
		return false
	}
	a.Collect(200 * time.Millisecond)
	if whispered(c) || !toldSilence(a, "You have been silenced for 2 days due to multiple reports of abusive chat from other players. Reason: spam") {
		t.Fatal("the whisper to a stranger reached him, or Alpha was not told")
	}
	if !whispered(b) {
		t.Fatal("the whisper to a friend did not reach him")
	}
	silence(f, a, f.h.Server.Now().Add(-time.Minute).Unix(), "spam")
	if !teamLine(a, c, f.h.Server.Social.General, "free again") {
		t.Fatal("a silence that is over still refuses the line")
	}
}

// The silence line counts the time left as the client's silence box does, rounded down, so the two agree.
func TestSilenceTextCountsTheTimeLeftAsTheClient(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	for left, want := range map[time.Duration]string{
		30 * time.Second: "1 minute", 90 * time.Minute: "1 hour", time.Hour: "1 hour", 24 * time.Hour: "1 day",
		48*time.Hour - time.Second: "1 day", 48 * time.Hour: "2 days", 7 * 24 * time.Hour: "7 days",
	} {
		p := &accounts.Profile{SilencedUntil: now.Add(left).Unix()}
		if got := handlers.SilenceText(p, now); got != "You have been silenced for "+want+" due to multiple reports of abusive chat from other players." {
			t.Errorf("%v left: %q", left, got)
		}
	}
}

// restrictionsPushed are the slots a push of the player's profile sets (41604) and clears (41605), by slot, and its
// silence flag (20811 +0x80).
func restrictionsPushed(f *fixture, p *player) (set map[uint64]uint64, cleared []uint64, flag bool) {
	f.t.Helper()
	p.Collect(200 * time.Millisecond)
	f.h.Server.LockState()
	f.h.Server.PushProfile(p.account, nil)
	f.h.Server.UnlockState()
	set = map[uint64]uint64{}
	for _, got := range p.Collect(300 * time.Millisecond) {
		switch {
		case got.CRC == jamgroups.Lobby && got.ID == 20811:
			flag = jamcodec.BoolAt(jamcodec.MessageAt(jamcodec.MessageAt(got.Value, "+0x78"), "+0x0"), "+0x8")
		case got.CRC != jamgroups.Restrictions:
		case got.ID == 41604:
			for _, slot := range jamcodec.ListAt(got.Value, "+0x78") {
				set[jamcodec.UintAt(slot.(jamcodec.Message), "+0x8")] = jamcodec.UintAt(slot.(jamcodec.Message), "+0x0")
			}
		case got.ID == 41605:
			cleared = append(cleared, jamcodec.UintAt(got.Value, "+0x78"))
		}
	}
	return set, cleared, flag
}

// Catches: a silence set or lifted while the player is connected not reaching its client's restriction table, which
// shows the silence box (slot 4, the end in Unix milliseconds) and takes it away (41605 of slot 4), or its silence flag
// (20811 +0x80).
func TestASilenceSetAndLiftedLiveReachesTheRestrictionTable(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	until := f.h.Server.Now().Add(48 * time.Hour).Unix()
	silence(f, a, until, "spam")
	if set, cleared, flag := restrictionsPushed(f, a); set[content.SlotSilence] != uint64(until)*1000 || slices.Contains(cleared, content.SlotSilence) || !flag {
		t.Fatalf("silenced: set %v, cleared %v, flag %v", set, cleared, flag)
	}
	silence(f, a, 0, "")
	if set, cleared, flag := restrictionsPushed(f, a); len(set) != 0 || !slices.Contains(cleared, content.SlotSilence) || flag {
		t.Fatalf("unsilenced: set %v, cleared %v, flag %v", set, cleared, flag)
	}
}

// Catches: a ban for the competitive season not locking the client's competitive cards (slot 8, for ever) while it is
// connected, or its lift not clearing the slot.
func TestABanForTheSeasonLocksTheCompetitiveCards(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	f.h.Server.LockState()
	a.account.Profile.CompBanSeason = f.h.Server.Content.Ranked.Current().Number
	f.h.Server.UnlockState()
	if set, cleared, _ := restrictionsPushed(f, a); set[content.SlotCompBan] != ^uint64(0) || slices.Contains(cleared, content.SlotCompBan) {
		t.Fatalf("banned for the season: set %v, cleared %v", set, cleared)
	}
	f.h.Server.LockState()
	a.account.Profile.CompBanSeason = 0
	f.h.Server.UnlockState()
	if set, cleared, _ := restrictionsPushed(f, a); len(set) != 0 || !slices.Contains(cleared, content.SlotCompBan) {
		t.Fatalf("lifted: set %v, cleared %v", set, cleared)
	}
}
