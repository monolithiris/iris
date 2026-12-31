// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// teamsOf are the teams of the players in the match, -1 for one who is not in it.
func teamsOf(f *fixture, players []*player, match gamehost.MatchID) []int {
	f.t.Helper()
	lineup, err := f.h.Game.Lineup(f.t.Context(), match)
	if err != nil {
		f.t.Fatal(err)
	}
	teams := make([]int, len(players))
	for i, p := range players {
		teams[i] = -1
		for _, e := range lineup {
			if e.Account == p.account.ID {
				teams[i] = e.Team
			}
		}
	}
	return teams
}

// .map and the admin act start take the whole group to one match: on the blue team while it has places, then on the red one. A
// member's game in another match goes to the menu first, and the group's search ends in every client.
//
// Catches: the group left behind in the menu, two members with one place, a member's game sent to a second match from its first
// (a black screen), and a client that shows a search which is over, or whose pop would take the group out of the map again.
func TestMapTakesTheGroupAlong(t *testing.T) {
	for _, how := range []string{"chat", "admin"} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
			players := f.group("Alpha", "Bravo", "Charlie")
			a, b := players[0], players[1]
			old, err := f.h.Game.CreateMatch(t.Context(), gamehost.MapSpec{TeamSizes: [2]int{6, 6}}, []gamehost.PlayerSpec{{Account: b.account.ID}}, 0)
			if err != nil {
				t.Fatal(err)
			}
			f.h.Game.Connect(b.account.ID)
			a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
			for _, p := range players {
				p.Expect(jamgroups.Queue, 44201)
			}
			if how == "chat" {
				a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x90": ".map hanamura 2", "+0xB8": 0})
			} else {
				f.h.Server.LockState()
				_, err := f.mm.StartFor(a.account.ID, "hanamura", matchmaker.MapRequest{Players: 2})
				f.h.Server.UnlockState()
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, p := range players {
				p.Expect(jamgroups.Queue, 44202) // before the 20600, or the menu keeps showing the search
				p.Expect(jamgroups.Handoff, 20600)
			}
			if n := f.mm.Waiting(); n != 0 {
				t.Errorf("%d players still search", n)
			}
			if going, _ := f.h.Game.GoingHome(t.Context(), b.account.ID, old[0].Match); !going {
				t.Error("Bravo's game was not sent to the menu from its old match")
			}
			match := matchOf(f, a)
			if spec, _ := f.h.Game.MatchSpec(match); spec.MapGUID != guidname.MapHanamura || spec.TeamSizes != [2]int{2, 2} {
				t.Errorf("the match is %+v, want Hanamura with 2 places a team", spec)
			}
			if teams := teamsOf(f, players, match); !slices.Equal(teams, []int{0, 0, 1}) {
				t.Errorf("the group sits on teams %v, want 0 0 1", teams)
			}
		})
	}
}

// Catches: a group cut to the places of the match, and a refused .map that ended the group's search all the same.
func TestMapRefusesAGroupTheMatchHasNoPlacesFor(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
	players := f.group("Alpha", "Bravo", "Charlie")
	a := players[0]
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
	a.Expect(jamgroups.Queue, 44201)
	reply, got := f.ask(a, ".map hanamura 1")
	if want := "Nothing started: the group does not fit the match: 3 players, 2 places."; reply != want {
		t.Errorf("%q, want %q", reply, want)
	}
	if len(messagesOf(got, jamgroups.Handoff, 20600))+len(keysOf(got, 44202)) != 0 || f.mm.Waiting() != 3 {
		t.Errorf("the refused .map changed something: %d players search", f.mm.Waiting())
	}
	for _, p := range players {
		if in, _ := f.h.Game.PlayerOf(t.Context(), p.account.ID); in != nil {
			t.Errorf("%s is in match %s", p.account.Name, in.Match.Label())
		}
	}
	// The Practice Range has places for the whole group.
	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x90": ".map practice range", "+0xB8": 0})
	for _, p := range players {
		p.Expect(jamgroups.Handoff, 20600)
	}
	if teams := teamsOf(f, players, matchOf(f, a)); !slices.Equal(teams, []int{0, 0, 0}) {
		t.Errorf("the group sits on teams %v in the Practice Range, want 0 0 0", teams)
	}
}

// A .map whose match does not start says so and leaves the group its search and its found match. Catches: "Loading ..." for a match that
// does not come, and a group out of its queue for nothing.
func TestAMapThatDoesNotStartChangesNothing(t *testing.T) {
	t.Parallel()
	for _, refusal := range []error{atCapacity, context.DeadlineExceeded} {
		f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
		a := f.group("Alpha", "Bravo")[0]
		a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
		a.Expect(jamgroups.Queue, 44201)
		f.h.Server.Game = &fullHost{GameHost: f.h.Server.Game, err: refusal}
		reply, got := f.ask(a, ".map hanamura")
		if errors.Is(refusal, gamehost.ErrAtCapacity) { // the first line says why
			reply = serverChatText(t, a.Expect(jamgroups.ChatIn, 20400).Value)
		}
		if reply != "Hanamura did not start." || len(keysOf(got, 44202)) != 0 || f.mm.Waiting() != 2 {
			t.Errorf("%v: %q, and %d players still search, want 2", refusal, reply, f.mm.Waiting())
		}
	}
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2, FoundSeconds: time.Second})
	a := f.group("Alpha", "Bravo")[0]
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
	testutil.WaitFor(t, "Game Found!", func() bool { return f.mm.InGameFound() == 2 })
	f.h.Server.LockState()
	f.h.Server.Game = &fullHost{GameHost: f.h.Server.Game, err: atCapacity}
	f.h.Server.UnlockState()
	f.ask(a, ".map hanamura")
	a.Expect(jamgroups.Handoff, 20600)
}

// Catches: a member of the group on the monsters' team, which has no place for a player.
func TestMapWithPlayersKeepsAMissionsTeams(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.group("Alpha", "Bravo")[0]
	if reply, _ := f.ask(a, ".map junkenstein 1"); reply != "Nothing started: the group does not fit the match: 2 players, 1 places." {
		t.Errorf("a group of 2 in a mission for 1: %q", reply)
	}
	f.ask(a, ".map junkenstein 2")
	if spec, _ := f.h.Game.MatchSpec(matchOf(f, a)); spec.TeamSizes != [2]int{2, 0} {
		t.Errorf("the mission has places %v, want 2 and 0", spec.TeamSizes)
	}
}

// Catches: a group whose clients lost their room to .map, while the server kept them in it and out of every queue.
func TestMapInACustomGameRoomIsRefused(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.group("Alpha")[0]
	createRoom(a, "Alpha's Game")
	a.Expect(jamgroups.CustomGames, 23310)
	if reply, _ := f.ask(a, ".map hanamura"); reply != "Leave the custom game first." {
		t.Errorf("%q", reply)
	}
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	if _, err := f.mm.StartFor(a.account.ID, "hanamura", matchmaker.MapRequest{}); !errors.Is(err, matchmaker.ErrInRoom) {
		t.Errorf("the admin act start: %v, want ErrInRoom", err)
	}
}

// Catches: a member who plays as a guest in another player's custom game and stays its guest on the server after .map took it out, so that
// its own .map, .que and Create Game are refused from then on.
func TestMapTakesAGuestOutOfAnothersRoom(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	players := f.group("Alpha", "Bravo")
	a, b, host := players[0], players[1], f.login("Charlie")
	createRoom(host, "Charlie's Game")
	host.Expect(jamgroups.MatchLobby, 53002)
	f.h.Server.LockState()
	room := f.h.Server.Social.PartyIfAny(host.account)
	joined := room.Custom.AddGuest(b.account)
	f.h.Server.UnlockState()
	if !joined {
		t.Fatal("Bravo did not join the room")
	}
	f.ask(a, ".map hanamura")
	b.Expect(jamgroups.CustomGames, 23311)
	b.Expect(jamgroups.Handoff, 20600)
	f.h.Server.LockState()
	defer f.h.Server.UnlockState()
	if f.h.Server.Social.GuestRoom(b.account) != nil {
		t.Error("Bravo is still a guest of the room")
	}
}

// Catches: a player with no group who loses its search to .map (it goes on, as with the Practice Range), or an option of .map that
// went with the group's seats.
func TestMapOfAPlayerAloneIsAsBefore(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 50})
	a := f.group("Alpha")[0]
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
	a.Expect(jamgroups.Queue, 44201)
	reply, got := f.ask(a, ".map hanamura 0x0230000000000014 3")
	if len(messagesOf(got, jamgroups.Handoff, 20600)) != 1 || len(keysOf(got, 44202)) != 0 || f.mm.Waiting() != 1 {
		t.Errorf("%q: a player alone goes to the map and searches on; %d search", reply, f.mm.Waiting())
	}
	match := matchOf(f, a)
	spec, _ := f.h.Game.MatchSpec(match)
	if spec.MapGUID != guidname.MapHanamura || spec.ModeGUID != 0x0230000000000014 || spec.TeamSizes != [2]int{3, 3} {
		t.Errorf("%q started %+v", reply, spec)
	}
	if teams := teamsOf(f, []*player{a}, match); teams[0] != 0 {
		t.Errorf("the player is on team %d, want the blue one", teams[0])
	}
}

// Catches: the match of a queue that popped just before .map taking the group out of the map when its "Game Found!" is over.
func TestMapDuringGameFoundKeepsTheGroupOnTheMap(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2, FoundSeconds: 2 * time.Second})
	players := f.group("Alpha", "Bravo")
	a := players[0]
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
	testutil.WaitFor(t, "Game Found!", func() bool { return f.mm.InGameFound() == 2 })
	f.ask(a, ".map hanamura")
	var handoffs int
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
		handoffs += len(messagesOf(a.Collect(200*time.Millisecond), jamgroups.Handoff, 20600))
	}
	if spec, _ := f.h.Game.MatchSpec(matchOf(f, a)); handoffs != 1 || spec.MapGUID != guidname.MapHanamura {
		t.Errorf("%d matches were sent to the client, the last on map %X; want Hanamura alone", handoffs, spec.MapGUID)
	}
}
