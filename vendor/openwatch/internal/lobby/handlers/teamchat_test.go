// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
	"openwatch/internal/testutil"
	"openwatch/internal/voice"
)

// practice starts the Practice Range for the player and its party, as its menu would, once what the logins sent has come.
func practice(f *fixture, a *player, party ...*player) {
	f.t.Helper()
	for _, p := range append(party, a) {
		p.Collect(200 * time.Millisecond)
	}
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	if _, err := f.mm.StartFor(a.account.ID, "practice", matchmaker.MapRequest{}); err != nil {
		f.t.Fatal(err)
	}
}

// chatsUntilHandoff are the chat channels the player joins (20402) and leaves (20404) until its 20600, in order.
func chatsUntilHandoff(t *testing.T, a *player) []lobbytest.Received {
	t.Helper()
	var chats []lobbytest.Received
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		m, ok := a.Next(time.Until(deadline))
		if !ok {
			break
		}
		switch {
		case m.CRC == jamgroups.Handoff && m.ID == 20600:
			return chats
		case m.CRC == jamgroups.ChatIn && (m.ID == 20402 || m.ID == 20404):
			chats = append(chats, m)
		}
	}
	t.Fatal("no 20600")
	return nil
}

// channelOf is the channel (+0x78) of a 20402 or 20404 as {id low, id high, type, index}.
func channelOf(m lobbytest.Received) [4]uint64 {
	channel := jamcodec.MessageAt(m.Value, "+0x78")
	id := jamcodec.MessageAt(channel, "+0x0")
	return [4]uint64{jamcodec.UintAt(id, "+0x0"), jamcodec.UintAt(id, "+0x8"), jamcodec.UintAt(channel, "+0x10"),
		jamcodec.UintAt(channel, "+0x14")}
}

func matchKey(id gamehost.MatchID) [2]uint64 { return [2]uint64{uint64(id[0]), uint64(id[1])} }

// On a server with voice chat, a match's players join the chat of their team ({match, 5, team}) right after the match's
// chat and before their 20600, the channel the client names its team voice channel after; a line in it reaches the team
// and no one else.
func TestAMatchOpensItsTeamsChatAfterTheMatchChat(t *testing.T) {
	f := newVoiceFixture(t, true)
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	joinParty(f, a, b)
	practice(f, a, b)
	match := matchKey(matchOf(f, a))
	for _, p := range []*player{a, b} {
		chats := chatsUntilHandoff(t, p)
		want := [][4]uint64{{0, 0, services.ChannelGeneral, 0}, {match[0], match[1], services.ChannelMatch, 0},
			{match[0], match[1], services.ChannelTeam, 0}}
		if len(chats) != 3 || chats[0].ID != 20404 || chats[1].ID != 20402 || chats[2].ID != 20402 {
			t.Fatalf("%s: chat messages %v", p.account.Name, chats)
		}
		for i := 1; i < 3; i++ {
			if got := channelOf(chats[i]); got != want[i] {
				t.Fatalf("%s: channel %d is %x, want %x", p.account.Name, i, got, want[i])
			}
		}
	}

	team := services.TeamChannel(match, 0)
	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": team, "+0x90": "push", "+0xB8": 0})
	line := b.Expect(jamgroups.ChatIn, 20400).Value
	if jamcodec.StringAt(line, "+0x100") != "push" || jamcodec.UintAt(jamcodec.MessageAt(line, "+0x78"), "+0x10") != services.ChannelTeam {
		t.Fatalf("Bravo read %v", line)
	}
	for _, got := range c.Collect(300 * time.Millisecond) {
		if got.CRC == jamgroups.ChatIn && got.ID == 20400 {
			t.Fatal("a player of no team of the match read the team's line")
		}
	}
	c.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": team, "+0x90": "in", "+0xB8": 0})
	for _, got := range b.Collect(300 * time.Millisecond) {
		if got.CRC == jamgroups.ChatIn && got.ID == 20400 {
			t.Fatal("a line from outside the team reached it")
		}
	}
}

// Without voice settings a match's players still join the chat of their team after the match's: the team chat is a
// chat tab of its own, voice or not, and a line in it reaches the team only.
func TestWithoutVoiceSettingsAMatchStillOpensItsTeamsChat(t *testing.T) {
	f := newVoiceFixture(t, false)
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	joinParty(f, a, b)
	practice(f, a, b)
	match := matchKey(matchOf(f, a))
	for _, p := range []*player{a, b} {
		chats := chatsUntilHandoff(t, p)
		if len(chats) != 3 || chats[0].ID != 20404 || chats[1].ID != 20402 || chats[2].ID != 20402 ||
			channelOf(chats[1])[2] != services.ChannelMatch ||
			channelOf(chats[2]) != [4]uint64{match[0], match[1], services.ChannelTeam, 0} {
			t.Fatalf("%s: chat messages %v", p.account.Name, chats)
		}
	}
	team := services.TeamChannel(match, 0)
	if !teamLine(a, b, team, "no voice") {
		t.Fatal("the teammate did not read the team's line")
	}
	if teamLine(a, c, team, "no voice either") {
		t.Fatal("a player of no team of the match read the team's line")
	}
}

// When the lobby's .team2 moves the player, its client leaves the old team's chat and joins the new one's; when its game
// leaves the match, it leaves its team's chat before the match's.
func TestTheTeamChatFollowsAMoveAndGoesWithTheMatch(t *testing.T) {
	f := newVoiceFixture(t, true)
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	practice(f, a)
	chatsUntilHandoff(t, a)
	id := matchOf(f, a)
	match := matchKey(id)
	f.h.Game.Connect(a.account.ID)

	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x90": ".team2", "+0xB8": 0})
	left := a.Expect(jamgroups.ChatIn, 20404)
	joined := a.Expect(jamgroups.ChatIn, 20402)
	if channelOf(left) != [4]uint64{match[0], match[1], services.ChannelTeam, 0} ||
		channelOf(joined) != [4]uint64{match[0], match[1], services.ChannelTeam, 1} {
		t.Fatalf("the move left %x and joined %x", channelOf(left), channelOf(joined))
	}
	if reply := serverChatText(t, a.Expect(jamgroups.ChatIn, 20400).Value); reply != "You play on team 2 now." {
		t.Fatalf("reply %q", reply)
	}

	f.h.Game.Disconnect(a.account.ID)
	f.h.Server.LockState()
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: a.account.ID, Match: id})
	f.h.Server.UnlockState()
	var gone [][4]uint64
	for len(gone) < 2 {
		gone = append(gone, channelOf(a.Expect(jamgroups.ChatIn, 20404)))
	}
	if gone[0] != [4]uint64{match[0], match[1], services.ChannelTeam, 1} || gone[1][2] != services.ChannelMatch {
		t.Fatalf("left %x", gone)
	}
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	if got := f.h.Server.Social.TeamChatOf(a.account); got != nil {
		t.Fatalf("still in the team chat %v", got)
	}
}

// teamLine sends a line in the team channel and reports whether the reader got it.
func teamLine(from, reader *player, team jamcodec.Message, text string) bool {
	from.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": team, "+0x90": text, "+0xB8": 0})
	for _, got := range reader.Collect(300 * time.Millisecond) {
		if got.CRC == jamgroups.ChatIn && got.ID == 20400 && jamcodec.StringAt(got.Value, "+0x100") == text {
			return true
		}
	}
	return false
}

// A custom game room's move while its match plays is the game server's move, and the team chat follows it: a member moved
// to the spectators leaves its team's chat and reads it no more, and moved onto the other team it joins that team's.
func TestTheTeamChatFollowsARoomsMoveWhileItsMatchPlays(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.MatchLobby, 53002)
	id := f.room(a).ID
	b.Send(jamgroups.MatchLobbyOut, 52900, jamcodec.Message{"+0x78": jamcodec.Message{"+0x0": []any{id[0], id[1]}}})
	b.Expect(jamgroups.CustomGames, 23320)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	b.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	for _, p := range []*player{a, b} {
		f.h.Game.Connect(p.account.ID)
		f.h.Server.LockState()
		handlers.GameJoined(f.h.Server, joinedOf(f, p.account.ID, match))
		f.h.Server.UnlockState()
	}
	key := matchKey(match)
	blue, red := services.TeamChannel(key, 0), services.TeamChannel(key, 1)
	f.h.Server.LockState()
	held := f.h.Server.Social.TeamChatOf(b.account)
	f.h.Server.UnlockState()
	if held["+0x14"] != 1 {
		t.Fatalf("Bravo holds %v, want the chat of team 1", held)
	}

	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{
		"+0x78": jamcodec.ID16(b.account.ID), "+0x88": uint8(2), "+0x89": uint8(3), "+0x8A": uint8(0xFF),
	})
	// the game server takes no move to the spectators: Bravo leaves the match and joins it again as one (watchAgain)
	testutil.WaitFor(t, "Bravo sent out of the match", func() bool {
		home, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, match)
		return home
	})
	f.h.Game.Disconnect(b.account.ID)
	f.h.Server.LockState()
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: b.account.ID, Match: match})
	f.h.Server.UnlockState()
	if got := channelOf(b.Expect(jamgroups.ChatIn, 20404)); got != [4]uint64{key[0], key[1], services.ChannelTeam, 1} {
		t.Fatalf("the spectator left %x", got)
	}
	b.Expect(jamgroups.Handoff, 20600)
	f.h.Game.Connect(b.account.ID)
	f.h.Server.LockState()
	handlers.GameJoined(f.h.Server, joinedOf(f, b.account.ID, match))
	f.h.Server.UnlockState()
	if teamLine(a, b, blue, "blue one") || teamLine(a, b, red, "red one") {
		t.Fatal("a spectator read a team's chat")
	}

	a.Send(jamgroups.GameRequest, 24017, jamcodec.Message{
		"+0x78": jamcodec.ID16(b.account.ID), "+0x88": uint8(0), "+0x89": uint8(0), "+0x8A": uint8(0xFF),
	})
	// back onto a team the same way: Bravo leaves the match and joins it again on team 0 (rejoinRoomMatch)
	testutil.WaitFor(t, "the spectator sent out of the match", func() bool {
		home, _ := f.h.Game.GoingHome(context.Background(), b.account.ID, match)
		return home
	})
	f.h.Game.Disconnect(b.account.ID)
	f.h.Server.LockState()
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: b.account.ID, Match: match})
	f.h.Server.UnlockState()
	// General again (GameLeft), then the match's chat and its team's before the handoff (enterGame)
	var joined []([4]uint64)
	for range 3 {
		joined = append(joined, channelOf(b.Expect(jamgroups.ChatIn, 20402)))
	}
	if got := joined[2]; got != [4]uint64{key[0], key[1], services.ChannelTeam, 0} {
		t.Fatalf("moved onto team 0 it joined %x", joined)
	}
	b.Expect(jamgroups.Handoff, 20600)
	f.h.Game.Connect(b.account.ID)
	f.h.Server.LockState()
	handlers.GameJoined(f.h.Server, joinedOf(f, b.account.ID, match))
	f.h.Server.UnlockState()
	if !teamLine(a, b, blue, "blue two") {
		t.Fatal("the new teammate does not read its team's chat")
	}
}

// pushTeam delivers the game server's gamehost.TeamChanged for the account, as the lobby's event loop does.
func pushTeam(f *fixture, account uint64, match gamehost.MatchID, team int) {
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	handlers.GameTeamChanged(f.h.Server, gamehost.TeamChanged{Account: account, Match: match, Team: team})
}

// A move the game server makes on its own (here the fake's, as a side the match applies once its mode names the sides)
// reaches the lobby as the match's TeamChanged: the moved player leaves its old team's chat and joins the new one's at
// once, with no line of its own, the old team no longer reads it or is read by it, and its line in its new team's chat
// goes out.
func TestATeamChatReachesOnlyTheTeamTheGameHasNow(t *testing.T) {
	f := newVoiceFixture(t, true)
	a, b := f.login("Alpha"), f.login("Bravo")
	joinParty(f, a, b)
	practice(f, a, b)
	id := matchOf(f, a)
	key := matchKey(id)
	blue, red := services.TeamChannel(key, 0), services.TeamChannel(key, 1)
	f.h.Game.Connect(b.account.ID)
	if err := f.h.Game.ChangeTeam(context.Background(), b.account.ID, 1); err != nil {
		t.Fatal(err)
	}
	a.Collect(200 * time.Millisecond)
	b.Collect(200 * time.Millisecond)
	pushTeam(f, b.account.ID, id, 1)
	left, joined := channelOf(b.Expect(jamgroups.ChatIn, 20404)), channelOf(b.Expect(jamgroups.ChatIn, 20402))
	if left != [4]uint64{key[0], key[1], services.ChannelTeam, 0} || joined != [4]uint64{key[0], key[1], services.ChannelTeam, 1} {
		t.Fatalf("the moved player left %x and joined %x", left, joined)
	}
	if teamLine(a, b, blue, "for blue") {
		t.Fatal("the moved player read its old team's chat")
	}
	if teamLine(b, a, blue, "from red") {
		t.Fatal("the moved player's line reached its old team")
	}
	if !teamLine(b, b, red, "red now") {
		t.Fatal("the moved player's line in its new team's chat did not go out")
	}
}

// The game test of 2026-11-13: a player the game server moves onto the other team, whose client still writes in the chat of
// the team it left (both teams' chats carry the match's id), reaches its new team: a line in a team chat is the writer's
// own team's, as the game server has it, and goes out in that team's channel. The team it left never reads it.
func TestALineInTheChatOfTheTeamLeftGoesToTheTeamNow(t *testing.T) {
	f := newVoiceFixture(t, true)
	a, b := f.login("Alpha"), f.login("Bravo")
	joinParty(f, a, b)
	practice(f, a, b)
	id := matchOf(f, a)
	key := matchKey(id)
	blue, red := services.TeamChannel(key, 0), services.TeamChannel(key, 1)
	f.h.Game.Connect(a.account.ID)
	f.h.Game.Connect(b.account.ID)
	pushTeam(f, b.account.ID, id, 1)
	a.Collect(200 * time.Millisecond)
	b.Collect(200 * time.Millisecond)
	pushTeam(f, a.account.ID, id, 1)
	a.Expect(jamgroups.ChatIn, 20404)
	a.Expect(jamgroups.ChatIn, 20402)

	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": blue, "+0x90": "old tab", "+0xB8": 0})
	var got *lobbytest.Received
	for _, m := range b.Collect(300 * time.Millisecond) {
		if m.CRC == jamgroups.ChatIn && m.ID == 20400 && jamcodec.StringAt(m.Value, "+0x100") == "old tab" {
			got = &m
		}
	}
	if got == nil {
		t.Fatal("the line written in the chat of the team left did not reach the new teammate")
	}
	if channelOf(*got) != channelOf(lobbytest.Received{Value: jamcodec.Message{"+0x78": red}}) {
		t.Fatalf("delivered in %x, want the chat of team 1", channelOf(*got))
	}
	pushTeam(f, b.account.ID, id, 0)
	b.Collect(200 * time.Millisecond)
	if teamLine(a, b, red, "not for blue") || teamLine(a, b, blue, "nor this") {
		t.Fatal("a line reached the team the writer is not on")
	}
}

// A game that leaves its match while its player is offline gives up its team chat seat too.
func TestAnOfflineGamesLeaveGivesUpItsTeamChat(t *testing.T) {
	f := newVoiceFixture(t, true)
	offline, err := f.h.Registry.Get("Echo")
	if err != nil {
		t.Fatal(err)
	}
	match := gamehost.MatchID{7, 8}
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	f.h.Server.Social.OpenTeamChat(matchKey(match), 0, []*accounts.Account{offline})
	handlers.GameLeft(f.h.Server, gamehost.Left{Account: offline.ID, Match: match})
	if got := f.h.Server.Social.TeamChatOf(offline); got != nil {
		t.Fatalf("the offline player keeps %v", got)
	}
}

// A seat of another match (one whose leave never came) is no seat in this one: the lobby's move leaves that match's team
// chat and joins the team of the match the game server has the player in.
func TestAMoveReplacesASeatOfAnotherMatch(t *testing.T) {
	f := newVoiceFixture(t, true)
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	practice(f, a)
	chatsUntilHandoff(t, a)
	key := matchKey(matchOf(f, a))
	f.h.Game.Connect(a.account.ID)
	stale := [2]uint64{0x51, 0x52}
	f.h.Server.LockState()
	f.h.Server.Social.OpenTeamChat(stale, 0, []*accounts.Account{a.account})
	f.h.Server.UnlockState()
	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x90": ".team2", "+0xB8": 0})
	left, joined := channelOf(a.Expect(jamgroups.ChatIn, 20404)), channelOf(a.Expect(jamgroups.ChatIn, 20402))
	if left != [4]uint64{stale[0], stale[1], services.ChannelTeam, 0} || joined != [4]uint64{key[0], key[1], services.ChannelTeam, 1} {
		t.Fatalf("left %x and joined %x", left, joined)
	}
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	held := f.h.Server.Social.TeamChatOf(a.account)
	if got := channelOf(lobbytest.Received{Value: jamcodec.Message{"+0x78": held}}); got != joined {
		t.Fatalf("the seat kept is %x, want the one joined %x", got, joined)
	}
	if members := f.h.Server.Social.ChannelMembers(services.TeamChannel(stale, 1)); len(members) != 0 {
		t.Fatal("the other match's team chat holds the player")
	}
}

// sideHost is a game host whose matches have sides: the attacking side is team 1, and a choice of it moves the player there.
type sideHost struct{ gamehost.GameHost }

func (h sideHost) ChooseSide(ctx context.Context, account uint64, _ gamehost.Side) (gamehost.SideChoice, error) {
	if err := h.ChangeTeam(ctx, account, 1); err != nil {
		return gamehost.SideChoice{}, err
	}
	return gamehost.SideChoice{Team: 2, Moved: true}, nil
}

// A side's choice that moves the player at once (.team attack) takes its team chat along, as .team1 and .team2 do.
func TestTheTeamChatFollowsASideChoice(t *testing.T) {
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	practice(f, a)
	chatsUntilHandoff(t, a)
	key := matchKey(matchOf(f, a))
	f.h.Game.Connect(a.account.ID)
	f.h.Server.LockState()
	f.h.Server.Game = sideHost{f.h.Server.Game}
	f.h.Server.UnlockState()
	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x90": ".team attack", "+0xB8": 0})
	left, joined := channelOf(a.Expect(jamgroups.ChatIn, 20404)), channelOf(a.Expect(jamgroups.ChatIn, 20402))
	if left != [4]uint64{key[0], key[1], services.ChannelTeam, 0} || joined != [4]uint64{key[0], key[1], services.ChannelTeam, 1} {
		t.Fatalf("the side's choice left %x and joined %x", left, joined)
	}
}

// lineupCounter counts the lobby's calls for a lineup.
type lineupCounter struct {
	gamehost.GameHost
	calls atomic.Int64
}

func (c *lineupCounter) Lineup(ctx context.Context, id gamehost.MatchID) ([]gamehost.LineupEntry, error) {
	c.calls.Add(1)
	return c.GameHost.Lineup(ctx, id)
}

// A team chat line goes by the teams the game server pushed: 8 lines of one team in a burst reach the team, and the
// game server is not asked for a lineup once.
func TestTeamChatLinesDoNotCallTheGameServerEach(t *testing.T) {
	f := newVoiceFixture(t, true)
	a, b := f.login("Alpha"), f.login("Bravo")
	joinParty(f, a, b)
	practice(f, a, b)
	blue := services.TeamChannel(matchKey(matchOf(f, a)), 0)
	a.Collect(200 * time.Millisecond)
	b.Collect(200 * time.Millisecond)
	counter := &lineupCounter{GameHost: f.h.Server.Game}
	f.h.Server.LockState()
	f.h.Server.Game = counter
	f.h.Server.UnlockState()
	const n = 8 // within the session's chat bound (lobby.DefaultChatBurst)
	for i := 0; i < n; i++ {
		a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": blue, "+0x90": "line " + strconv.Itoa(i), "+0xB8": 0})
	}
	got := 0
	for _, m := range b.Collect(time.Second) {
		if m.CRC == jamgroups.ChatIn && m.ID == 20400 && strings.HasPrefix(jamcodec.StringAt(m.Value, "+0x100"), "line ") {
			got++
		}
	}
	if got != n {
		t.Fatalf("b read %d of %d team lines", got, n)
	}
	if c := counter.calls.Load(); c != 0 {
		t.Fatalf("%d lineup calls for %d team lines", c, n)
	}
}

// The order of the 2026-11-13 Quick Play run: the matchmaker seats Bravo on team 2 (index 1), its game connects there, and
// the match moves it to team 1 at its spawn (a side the mode applies), which reaches the lobby only as the match's
// TeamChanged. Bravo leaves team 2's chat and voice room and joins team 1's chat at once; its join of team 1's voice
// channel is signed and team 2's refused; much later, its team line reaches its new teammate and a 51402 about it
// answers, all without one call to the game server.
func TestAMoveTheMatchMakesAtTheSpawnIsTheLobbysAtOnce(t *testing.T) {
	f := newVoiceFixture(t, true)
	rooms := withRooms(f)
	a, b := f.login("Alpha"), f.login("Bravo")
	host := inMatch(f, a, b)
	counter := &lineupCounter{GameHost: host}
	key := matchKey(host.match)
	f.h.Server.LockState()
	f.h.Server.Game = counter
	f.h.Server.Social.OpenTeamChat(key, 0, []*accounts.Account{a.account}) // the matchmaker's teams
	f.h.Server.Social.OpenTeamChat(key, 1, []*accounts.Account{b.account})
	handlers.GameJoined(f.h.Server, gamehost.Joined{Account: a.account.ID, Match: host.match, Team: 0})
	handlers.GameJoined(f.h.Server, gamehost.Joined{Account: b.account.ID, Match: host.match, Team: 1})
	f.h.Server.UnlockState()
	a.Collect(200 * time.Millisecond)
	b.Collect(200 * time.Millisecond)
	pushTeam(f, b.account.ID, host.match, 0) // "Bravo (team 1) changed team" at its spawn
	left, joined := channelOf(b.Expect(jamgroups.ChatIn, 20404)), channelOf(b.Expect(jamgroups.ChatIn, 20402))
	if left != [4]uint64{key[0], key[1], services.ChannelTeam, 1} || joined != [4]uint64{key[0], key[1], services.ChannelTeam, 0} {
		t.Fatalf("Bravo left %x and joined %x", left, joined)
	}
	if !rooms.has(b.account.ID, teamChat(host, 1)) {
		t.Fatalf("Bravo was not taken out of team 2's voice room: %v", rooms.left)
	}
	if askChannel(b, 1, voice.ChatChannelName(teamChat(host, 1))) || !askChannel(b, 2, voice.ChatChannelName(teamChat(host, 0))) {
		t.Fatal("Bravo's voice join went by its old team")
	}
	if !teamLine(b, a, teamChat(host, 0), "much later") {
		t.Fatal("Bravo's team line did not reach its new teammate")
	}
	number := uint64(voice.ChannelNumber(voice.ChatChannelName(teamChat(host, 0))))
	a.Send(jamgroups.VoiceOut, 51402, jamcodec.Message{"+0x78": fmt.Sprintf("ow%016x", b.account.ID), "+0xA0": number, "+0xA4": 5})
	if got := a.Expect(jamgroups.Voice, 51502).Value; jamcodec.UintAt(jamcodec.MessageAt(got, "+0x78"), "+0x0") != b.account.ID {
		t.Fatalf("the member record about Bravo: %v", got)
	}
	if n := counter.calls.Load(); n != 0 {
		t.Fatalf("%d lineup calls", n)
	}
}
