// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"sync"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/services"
	"openwatch/internal/testutil"
)

// say types the text in a chat and returns the text of the server's answer.
func (f *fixture) say(a *player, text string) string {
	f.t.Helper()
	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x90": text, "+0xB8": 0})
	line := a.Expect(jamgroups.ChatIn, 20400).Value
	member := jamcodec.MessageAt(line, "+0x90")
	if id := jamcodec.MessageAt(jamcodec.MessageAt(member, "+0x0"), "+0x0"); jamcodec.UintAt(id, "+0x0") == a.account.ID {
		return jamcodec.StringAt(line, "+0x100")
	}
	return serverChatText(f.t, line)
}

// teamHost is a game host that answers ChangeTeam with the error it is given and keeps the last call.
type teamHost struct {
	gamehost.GameHost
	err error

	mu      sync.Mutex
	account uint64
	team    int
	calls   int
}

func (r *teamHost) ChangeTeam(_ context.Context, account uint64, team int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.account, r.team, r.calls = account, team, r.calls+1
	return r.err
}

// .team1 and .team2 ask the game server for team 0 and team 1, whatever case they are typed in, and the reply says how it
// went. Outside a match the fake game host has no player, so the lobby's own answer is that the player is not in one.
func TestTheTeamCommandsAskForTeamsOneAndTwo(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	if got, want := f.say(a, ".team2"), "You are not in a match."; got != want {
		t.Fatalf(".team2 outside a match: got %q, want %q", got, want)
	}
	host := &teamHost{GameHost: f.h.Server.Game}
	f.h.Server.Game = host
	for _, c := range []struct {
		text, reply string
		team        int
	}{
		{".team2", "You play on team 2 now.", 1},
		{".TEAM1", "You play on team 1 now.", 0},
		{".team1", "You play on team 1 now.", 0},
	} {
		t.Run(c.text, func(t *testing.T) {
			if got := f.say(a, c.text); got != c.reply {
				t.Fatalf("got %q, want %q", got, c.reply)
			}
			host.mu.Lock()
			defer host.mu.Unlock()
			if host.account != a.account.ID || host.team != c.team {
				t.Fatalf("got account %X on team %d, want %X on team %d", host.account, host.team, a.account.ID, c.team)
			}
		})
	}
}

// The reply to a refused team command says why; .team3 is no command, so it is ordinary text.
func TestTheRepliesToARefusedTeamCommandNameTheReason(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	host := &teamHost{GameHost: f.h.Server.Game}
	f.h.Server.Game = host
	for _, c := range []struct {
		name  string
		err   error
		reply string
	}{
		{"a free-for-all", gamehost.ErrNoTeam, "Your match has no team 2."},
		{"a full team", gamehost.ErrTeamFull, "Team 2 is full in this match."},
		{"no game server", gamehost.ErrUnavailable, "The game server is not available."},
		{"no match", gamehost.ErrNotPlaying, "You are not in a match."},
	} {
		t.Run(c.name, func(t *testing.T) {
			host.err = c.err
			if got := f.say(a, ".team2"); got != c.reply {
				t.Fatalf("got %q, want %q", got, c.reply)
			}
		})
	}
	host.mu.Lock()
	before := host.calls
	host.mu.Unlock()
	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x90": ".team3", "+0xB8": 0})
	// the answer to .team1 arrives after .team3 was dealt with; .team3 is plain chat, whose echo may come first
	if f.say(a, ".team1") == ".team3" {
		a.Expect(jamgroups.ChatIn, 20400) // .team1's answer
	}
	host.mu.Lock()
	defer host.mu.Unlock()
	if host.calls != before+1 {
		t.Fatalf("got %d calls after .team3 and .team1, want one (.team3 is not a command)", host.calls-before)
	}
}

// The cases below are main's (custom game rooms), on this branch's ChangeTeam(account, team).

// teamOf is the account's team in the lineup of its match.
func (f *fixture) teamOf(a *player) int {
	f.t.Helper()
	lineup, err := f.h.Game.Lineup(context.Background(), matchOf(f, a))
	if err != nil {
		f.t.Fatal(err)
	}
	for _, entry := range lineup {
		if entry.Account == a.account.ID {
			return entry.Team
		}
	}
	f.t.Fatalf("account %X is not in the lineup %+v", a.account.ID, lineup)
	return -1
}

// The reply to a refused team command in the room's match says why; a player the match does not have takes the seat.
func TestTheRepliesToARefusedTeamCommandInARoomNameTheReason(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	f.h.Game.Connect(a.account.ID)
	testutil.WaitFor(t, "the room's match", func() bool {
		f.h.Server.LockState()
		defer f.h.Server.UnlockState()
		return f.h.Server.Social.PartyOf(a.account).Custom.Match != [2]int64{}
	})
	host := &teamHost{GameHost: f.h.Server.Game}
	f.h.Server.Game = host
	for _, c := range []struct {
		name  string
		err   error
		reply string
	}{
		{"a free-for-all", gamehost.ErrNoTeam, "Your match has no team 2."},
		{"no game server", gamehost.ErrUnavailable, "The game server is not available."},
		{"not in the room's match", gamehost.ErrNotPlaying, "You sit on team 2 of the room now."},
	} {
		t.Run(c.name, func(t *testing.T) {
			host.mu.Lock()
			host.err = c.err
			host.mu.Unlock()
			if got := f.say(a, ".team2"); got != c.reply {
				t.Fatalf("got %q, want %q", got, c.reply)
			}
		})
	}
}

// In a custom game room the team commands seat the player on that team, and the roster shows it; in the room's match
// the player changes team there too.
func TestTheTeamCommandsSeatThePlayerInItsRoom(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)

	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": f.h.Server.Social.General, "+0x90": ".team2", "+0xB8": uint64(0)})
	roster := a.Expect(jamgroups.MatchLobby, 53002)
	row := jamcodec.ListAt(roster.Value, "+0x78")[0].(jamcodec.Message)
	if team, section := jamcodec.UintAt(row, "+0xA8"), jamcodec.UintAt(row, "+0xAC"); team != 1 || section != 0 {
		t.Fatalf("got the roster's row at team %d, section %d; want team 1 of the teams", team, section)
	}
	reply := serverChatText(t, a.Expect(jamgroups.ChatIn, 20400).Value)
	if want := "You sit on team 2 of the room now."; reply != want {
		t.Fatalf("got %q, want %q", reply, want)
	}

	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	a.Expect(jamgroups.Handoff, 20600)
	f.h.Game.Connect(a.account.ID)
	if got, want := f.say(a, ".team1"), "You play on team 1 now, and sit on it in the room."; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got := f.teamOf(a); got != 0 {
		t.Fatalf("got team %d in the match, want 0", got)
	}
	want := services.CustomSlot{Section: services.SectionTeams, Team: 0, Slot: 0}
	if got := f.room(a).Slots[a.account.ID]; got != want {
		t.Fatalf("got the seat %+v, want %+v", got, want)
	}
}

// A team of the room whose six seats are taken refuses the command, and the player keeps its seat.
func TestATeamCommandToAFullTeamOfTheRoomIsRefused(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	f.h.Server.LockState()
	slots := f.h.Server.Social.PartyOf(a.account).Custom.Slots
	for slot := range 6 {
		slots[uint64(1000+slot)] = services.CustomSlot{Section: services.SectionTeams, Team: 1, Slot: slot}
	}
	f.h.Server.UnlockState()
	if got, want := f.say(a, ".team2"), "Team 2 of the room is full."; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	want := services.CustomSlot{Section: services.SectionTeams, Team: 0, Slot: 0}
	if got := f.room(a).Slots[a.account.ID]; got != want {
		t.Fatalf("got the seat %+v, want %+v", got, want)
	}
}
