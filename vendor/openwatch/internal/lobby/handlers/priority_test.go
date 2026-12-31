// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
)

// aborted is the line of the players whose match made room for an admin's, word for word as the server's owner gave it.
const aborted = "This game has been aborted to leave room for an admin session, Sorry!"

// notices are the texts of the 42402s among the messages.
func notices(got []lobbytest.Received) []string {
	var out []string
	for _, v := range messagesOf(got, 0x5F8C3ADD, lobby.NoticeMessage) {
		out = append(out, jamcodec.StringAt(v, "+0x78"))
	}
	return out
}

// askedHost keeps what the lobby asked a game server for.
type askedHost struct {
	gamehost.GameHost
	mu    sync.Mutex
	asked []string
}

func (h *askedHost) note(call string, priority bool, players []gamehost.PlayerSpec) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var admins []string
	for _, p := range players {
		if p.Admin {
			admins = append(admins, p.Name)
		}
	}
	h.asked = append(h.asked, fmt.Sprintf("%s of %d, priority %v, admins %v", call, len(players), priority, admins))
}

func (h *askedHost) CreateMatch(ctx context.Context, spec gamehost.MapSpec, players []gamehost.PlayerSpec, card uint64) ([]gamehost.Handoff, error) {
	h.note("a match", spec.Priority, players)
	return h.GameHost.CreateMatch(ctx, spec, players, card)
}

func (h *askedHost) JoinMatch(ctx context.Context, id gamehost.MatchID, players []gamehost.PlayerSpec) ([]gamehost.Handoff, error) {
	h.note("a join", false, players)
	return h.GameHost.JoinMatch(ctx, id, players)
}

// last is the last thing asked for.
func (h *askedHost) last() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.asked[len(h.asked)-1]
}

// Every way to a match says who of its players is an admin; only .map gives it priority. Catches: an admin's Practice Range, queue or
// custom game that cancels the match of other players.
func TestOnlyAnAdminsMapHasPriority(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 1})
	host := &askedHost{GameHost: f.h.Server.Game}
	f.h.Server.Game = host
	players := f.group("Alpha", "Bravo")
	a, b, c := players[0], players[1], f.login("Charlie")
	f.setAdmins("Alpha")
	out := func(players ...*player) {
		for _, p := range players {
			f.h.Game.Connect(p.account.ID)
			f.h.Game.Disconnect(p.account.ID)
		}
		f.gameEvents()
		for _, p := range players {
			p.Flush()
		}
	}
	check := func(how, want string, players ...*player) {
		t.Helper()
		for _, p := range players {
			p.Expect(jamgroups.Handoff, 20600)
		}
		if got := host.last(); got != want {
			t.Errorf("%s asked for %s, want %s", how, got, want)
		}
	}
	practice := jamcodec.Message{"+0x78": uint64(2), "+0x80": "", "+0xA8": uint64(4)}

	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x90": ".map hanamura", "+0xB8": 0})
	check(".map", "a match of 2, priority true, admins [Alpha]", a, b)
	out(a, b)
	a.Send(jamgroups.GameRequest, 24000, practice)
	check("the Practice Range", "a match of 2, priority false, admins [Alpha]", a, b)
	out(a, b)
	a.Send(jamgroups.ChatOut, 21700, jamcodec.Message{"+0x78": jamcodec.Message{}, "+0x90": ".map practice range", "+0xB8": 0})
	check(".map of the Practice Range", "a match of 2, priority false, admins [Alpha]", a, b)
	out(a, b)
	c.Send(jamgroups.GameRequest, 24000, practice)
	check("the Practice Range of a player", "a match of 1, priority false, admins []", c)
	out(c)
	c.enterQueue()
	check("a queue", "a match of 1, priority false, admins []", c)
	a.enterQueue()
	check("a queue whose match has room", "a join of 2, priority false, admins [Alpha]", a, b)
	out(a, b, c)
	a.enterQueue()
	check("a queue with an admin", "a match of 2, priority false, admins [Alpha]", a, b)
	out(a, b)
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	a.Send(jamgroups.GameRequest, 24018, jamcodec.Message{"+0x78": uint64(1)})
	check("a custom game", "a match of 2, priority false, admins [Alpha]", a, b)
}

// An admin whose .map a full server refuses reads that not even its priority made room, and that the map did not start; the others of
// its group read why as before. Catches: "Loading ..." for a match that does not come.
func TestARefusedAdminReadsThatPriorityDidNotHelp(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	players := f.group("Alpha", "Bravo")
	a, b := players[0], players[1]
	f.setAdmins("Alpha")
	f.h.Server.Game = &fullHost{GameHost: f.h.Server.Game, err: fmt.Errorf("%w: test", gamehost.ErrMatchLimit)}
	const why = "This server is full: it runs as many matches as its host allows."
	const again = " Please try again when a match has ended."
	first, _ := f.ask(a, ".map hanamura")
	if want := why + " There is no room even with admin priority: no other match can be cancelled for yours." + again; first != want {
		t.Errorf("the admin reads %q, want %q", first, want)
	}
	if then := serverChatText(t, a.Expect(jamgroups.ChatIn, 20400).Value); !strings.HasSuffix(then, " did not start.") {
		t.Errorf("the reply is %q", then)
	}
	if got := serverChatText(t, b.Expect(jamgroups.ChatIn, 20400).Value); got != why+again {
		t.Errorf("the other player reads %q, want %q", got, why+again)
	}
}

// A match that made room for an admin's counts for nobody: each of its players, and one whose game dropped and may rejoin, reads the
// one line, and nothing of a cheater; Rejoin Match goes and no profile changes. Catches: the popup of a cheat for an admin's match.
func TestAMatchThatMadeRoomForAnAdminCountsForNobody(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	match := rankedMatch(f, a, b)
	placed(c)
	f.gameLeft(gamehost.Left{Account: c.account.ID, Match: match, Ranked: true, Card: f.h.Server.Content.Ranked.Current().Card, Team: 1, Role: 2, Dropped: true})
	c.Expect(jamgroups.MatchLobby, 53000)
	players := []*player{a, b, c}
	profile := func(p *player) string {
		f.h.Server.LockState()
		defer f.h.Server.UnlockState()
		text, err := json.Marshal(p.account.Profile)
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	before := map[*player]string{}
	for _, p := range players {
		p.Flush()
		before[p] = profile(p)
	}
	if err := f.h.Game.CancelMatch(t.Context(), a.account.ID, 0); err != nil { // as the game server cancels one for an admin's
		t.Fatal(err)
	}
	f.gameEvents()
	for _, p := range []*player{a, b} {
		f.h.Game.Disconnect(p.account.ID)
	}
	f.gameEvents()
	for _, p := range players {
		got := p.Flush()
		if read := notices(got); !slices.Equal(read, []string{aborted}) {
			t.Errorf("%s reads %q, want the one line", p.account.Name, read)
		}
		if n := len(messagesOf(got, jamgroups.Ranked, 36313)); n != 0 {
			t.Errorf("%s is told of a cheater", p.account.Name)
		}
		if after := profile(p); after != before[p] {
			t.Errorf("%s's profile changed:\n%s\nwas\n%s", p.account.Name, after, before[p])
		}
	}
	c.Send(jamgroups.MatchLobbyOut, 52901, rejoinMessage(match))
	f.waitLines("no match to rejoin", 1)
}

// The players of a custom game that made room for an admin's go back to their room, which starts the next match.
func TestACustomGameThatMadeRoomStartsAgain(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	id := f.room(a).ID
	start := jamcodec.Message{"+0x78": uint64(1)}
	a.Send(jamgroups.GameRequest, 24018, start)
	a.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)
	f.gameEvents()
	if err := f.h.Game.CancelMatch(t.Context(), a.account.ID, 0); err != nil {
		t.Fatal(err)
	}
	f.gameEvents()
	if got := jamcodec.StringAt(a.Expect(0x5F8C3ADD, lobby.NoticeMessage).Value, "+0x78"); got != aborted {
		t.Errorf("the player reads %q", got)
	}
	f.h.Game.Disconnect(a.account.ID)
	f.gameEvents()
	a.Expect(jamgroups.MatchLobby, 53002)
	if room := f.room(a); room == nil || room.ID != id {
		t.Fatal("the room is gone after its match was cancelled")
	}
	a.Send(jamgroups.GameRequest, 24018, start)
	a.Expect(jamgroups.Handoff, 20600)
	if matchOf(f, a) == match {
		t.Error("the room's next match is the cancelled one")
	}
}
