// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/accounts"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby"
	"openwatch/internal/lobby/handlers"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// endHost is a game host that answers EndGame and CancelMatch with the error it is given.
type endHost struct {
	gamehost.GameHost
	err error
}

func (h endHost) EndGame(context.Context, uint64, gamehost.GameEnd) error { return h.err }
func (h endHost) CancelMatch(context.Context, uint64, uint64) error       { return h.err }

// rankedMatch is a match on the season's competitive card with the players connected, on teams 0 and 1 in turn.
func rankedMatch(f *fixture, players ...*player) gamehost.MatchID {
	f.t.Helper()
	card := f.h.Server.Content.Ranked.Current().Card
	var specs []gamehost.PlayerSpec
	for i, p := range players {
		placed(p)
		specs = append(specs, gamehost.PlayerSpec{Account: p.account.ID, Name: p.account.Name, Team: i % 2, Role: 2, Rank: &gamehost.Rank{}})
	}
	handoffs, err := f.h.Game.CreateMatch(context.Background(), gamehost.MapSpec{TeamSizes: [2]int{6, 6}}, specs, card)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, p := range players {
		f.h.Game.Connect(p.account.ID)
	}
	f.gameEvents()
	return handoffs[0].Match
}

// gameEvents gives the lobby what the game server reported so far, as internal/app's applyEvent does.
func (f *fixture) gameEvents() {
	s := f.h.Server
	for {
		select {
		case ev := <-f.h.Game.Events():
			s.LockState()
			switch e := ev.(type) {
			case gamehost.Joined:
				handlers.GameJoined(s, e)
			case gamehost.Left:
				handlers.GameLeft(s, e)
			case gamehost.Cancelled:
				handlers.GameCancelled(s, e)
			case gamehost.Finished:
				handlers.GameFinished(s, e)
			}
			s.UnlockState()
		default:
			return
		}
	}
}

// .endgame ends the match of the admin who types it: a draw with nothing after it, in any letter case, and a usage line for a word
// it does not know. Catches: a default of a victory, a typo that ended the match, a second end of a match that is over.
func TestTheEndGameCommandEndsTheMatch(t *testing.T) {
	t.Parallel()
	const usage = "Use .endgame victory, .endgame defeat, .endgame draw or .endgame cheat. It is a draw with nothing after it."
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	if got := f.say(a, ".endgame victory"); got != "You are not in a match." {
		t.Errorf("in the menu: %q", got)
	}
	for _, c := range []struct {
		text, reply string
		end         gamehost.GameEnd
	}{
		{".endgame", "The match ends now: draw.", gamehost.GameDraw},
		{".endgame draw", "The match ends now: draw.", gamehost.GameDraw},
		{".endgame victory", "The match ends now: victory.", gamehost.GameVictory},
		{".EndGame  DEFEAT", "The match ends now: defeat.", gamehost.GameDefeat},
		{".endgame win", usage, ""},
		{".endgame victory now", usage, ""},
	} {
		handoffs, err := f.h.Game.CreateMatch(context.Background(), gamehost.MapSpec{TeamSizes: [2]int{1, 1}},
			[]gamehost.PlayerSpec{{Account: a.account.ID, Name: "Alpha"}}, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.h.Game.Connect(a.account.ID)
		f.gameEvents()
		if got := f.say(a, c.text); got != c.reply {
			t.Errorf("%s: %q, want %q", c.text, got, c.reply)
		}
		wantBy := a.account.ID
		if c.end == "" {
			wantBy = 0
		}
		if end, by := f.h.Game.EndedAs(handoffs[0].Match); end != c.end || by != wantBy {
			t.Errorf("%s ended the match as %q for %X, want %q for %X", c.text, end, by, c.end, wantBy)
		}
		if c.end != "" {
			for _, again := range []string{".endgame", ".endgame cheat"} {
				if got := f.say(a, again); got != "Your match is over already." {
					t.Errorf("%s after %s: %q", again, c.text, got)
				}
			}
		}
		f.h.Game.Disconnect(a.account.ID)
		f.gameEvents()
	}
	game := f.h.Server.Game
	for _, c := range []struct {
		err         error
		text, reply string
	}{
		{gamehost.ErrNoDraw, ".endgame", "A mission is won or lost: use .endgame victory or .endgame defeat."},
		{gamehost.ErrOnlyVictory, ".endgame defeat", "A free-for-all ends with the player who won it: use .endgame victory."},
		{gamehost.ErrNoTeam, ".endgame victory", "You are on no team: use .endgame draw."},
		{gamehost.ErrNoGameEnd, ".endgame victory", "This mode has no way to end its match by a command."},
		{gamehost.ErrNoGameEnd, ".endgame cheat", "The Practice Range and the Tutorial have no result to cancel."},
		{gamehost.ErrNoTests, ".endgame", "Your match takes no test commands."},
		{gamehost.ErrUnavailable, ".endgame cheat", "The game server is not available."},
	} {
		f.h.Server.LockState()
		f.h.Server.Game = endHost{game, c.err}
		f.h.Server.UnlockState()
		if got := f.say(a, c.text); got != c.reply {
			t.Errorf("%s refused with %v: %q, want %q", c.text, c.err, got, c.reply)
		}
	}
}

// .endgame cheat cancels a competitive match: everyone in it, and a player whose game dropped and may rejoin, gets the client's
// notice (36313 with an id that is not 0, which the client takes for none), Rejoin Match goes, and no profile changes, not even
// that of a player who had just pressed Leave. Catches: a leave, a loss or a suspension for a cancelled match.
func TestEndGameCheatCancelsTheMatchForEveryone(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a, b, c := f.login("Alpha"), f.login("Bravo"), f.login("Charlie")
	f.h.Server.ChatCommands = func(who *accounts.Account) bool { return who == a.account }
	match := rankedMatch(f, a, b)
	placed(c)
	f.gameLeft(gamehost.Left{Account: c.account.ID, Match: match, Ranked: true, Card: f.h.Server.Content.Ranked.Current().Card, Team: 1, Role: 2, Dropped: true})
	c.Expect(jamgroups.MatchLobby, 53000)
	b.Send(jamgroups.MatchLobbyOut, 52902, rejoinMessage(match))
	f.waitLines("Leave (52902)", 1)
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
	if got, want := f.say(a, ".endgame cheat"), "The match is cancelled: it counts for nobody still in it, and everyone goes back to the menu."; got != want {
		t.Fatalf("the reply is %q, want %q", got, want)
	}
	for _, p := range []*player{a, b} {
		if home, err := f.h.Game.GoingHome(context.Background(), p.account.ID, match); err != nil || !home {
			t.Errorf("%s is not sent home: %v %v", p.account.Name, home, err)
		}
	}
	f.gameEvents()
	for _, p := range []*player{a, b} {
		f.h.Game.Disconnect(p.account.ID)
	}
	f.gameEvents()
	for _, p := range players {
		got := p.Flush()
		notices := messagesOf(got, jamgroups.Ranked, 36313)
		if len(notices) != 1 {
			t.Fatalf("%s got %d notices of the cancel, want one", p.account.Name, len(notices))
		}
		id := jamcodec.MessageAt(notices[0], "+0x78")
		if jamcodec.UintAt(id, "+0x0") != f.h.Registry.Bot.ID || jamcodec.UintAt(id, "+0x0") == 0 || jamcodec.UintAt(id, "+0x8") != jamcodec.DefaultHigh {
			t.Errorf("%s's notice names %v, want the server's bot", p.account.Name, id)
		}
		if p != b && len(messagesOf(got, jamgroups.MatchLobby, 53003)) == 0 { // Bravo's client left it by itself
			t.Errorf("%s keeps the match lobby", p.account.Name)
		}
		if after := profile(p); after != before[p] {
			t.Errorf("%s's profile changed:\n%s\nwas\n%s", p.account.Name, after, before[p])
		}
	}
	c.Send(jamgroups.MatchLobbyOut, 52901, rejoinMessage(match))
	f.waitLines("no match to rejoin", 1)
}

// A ban's cancel names the banned player: the others get the notice with its id, and the banned one, whose game is shown its ban, none.
func TestABannedPlayersMatchIsCancelledWithItsID(t *testing.T) {
	t.Parallel()
	f := newFixtureWith(t, matchmaker.Settings{}, lobby.Settings{})
	a, b := f.login("Alpha"), f.login("Bravo")
	rankedMatch(f, a, b)
	if err := f.h.Game.CancelMatch(context.Background(), b.account.ID, b.account.ID); err != nil {
		t.Fatal(err)
	}
	a.Flush()
	b.Flush()
	f.gameEvents()
	notices := messagesOf(a.Flush(), jamgroups.Ranked, 36313)
	if len(notices) != 1 || !reflect.DeepEqual(notices[0], jamcodec.Message{"+0x78": id16(b.account)}) {
		t.Errorf("Alpha got %v, want one notice that names Bravo", notices)
	}
	if notices := messagesOf(b.Flush(), jamgroups.Ranked, 36313); len(notices) != 0 {
		t.Errorf("the banned player got %v", notices)
	}
}

// The players of a custom game that is cancelled go back to their room, which can start the next match.
func TestEndGameCheatSendsACustomGameBackToItsRoom(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	f.h.Server.ChatCommands = func(*accounts.Account) bool { return true }
	createRoom(a, "Room")
	a.Expect(jamgroups.MatchLobby, 53002)
	id := f.room(a).ID
	start := jamcodec.Message{"+0x78": uint64(1)}
	a.Send(jamgroups.GameRequest, 24018, start)
	a.Expect(jamgroups.Handoff, 20600)
	match := matchOf(f, a)
	f.h.Game.Connect(a.account.ID)
	f.gameEvents()
	f.say(a, ".endgame cheat")
	f.gameEvents()
	a.Expect(jamgroups.Ranked, 36313)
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

// A match cancelled before its players' games are sent to it, during "Game Found!" or while a game still leaves its old match for a .map,
// sends nobody there: they stay in the menu, in General. Catches: a 20600 to a dead match, and players left without General for good.
func TestAMatchCancelledBeforeItsHandoffSendsNobodyThere(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"Game Found!", ".map from a match"} {
		f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2, FoundSeconds: time.Second})
		players := f.group("Alpha", "Bravo")
		a, b := players[0], players[1]
		if how == "Game Found!" {
			a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
			testutil.WaitFor(t, how, func() bool { return f.mm.InGameFound() == 2 })
		} else {
			practice(f, a)
			f.ask(a, ".map hanamura")
		}
		a.Flush()
		if err := f.h.Game.CancelMatch(t.Context(), b.account.ID, b.account.ID); err != nil {
			t.Fatal(err)
		}
		f.gameEvents()
		got := a.Collect(matchmaker.AwaySeconds + time.Second)
		if n := len(messagesOf(got, jamgroups.Handoff, 20600)); n != 0 {
			t.Errorf("%s: the game is sent to the cancelled match", how)
		}
		if read := lines(got); len(read) != 0 {
			t.Errorf("%s: %q beside the cheater's notice", how, read)
		}
		f.h.Server.LockState()
		if f.h.Server.Social.MatchChatOf(a.account) != nil && how == "Game Found!" {
			t.Errorf("%s: the player is in the match's chat", how)
		}
		f.h.Server.UnlockState()
	}
}

// A competitive match that a player quits during "Game Found!" is cancelled with no notice, and its players read to search again; one who is
// out of it by its own act, or whose old game in the same match only now goes, reads nothing, and the latter's new seat is kept.
// Catches: "Game Found!" and then nothing, and a good seat taken for the old one.
func TestAFoundMatchThatGoesTellsItsPlayers(t *testing.T) {
	t.Parallel()
	const line = "Your match was cancelled before it began. Please search again."
	for _, c := range []struct {
		name          string
		left          gamehost.Left
		lines, handed int
	}{
		{"cancelled", gamehost.Left{Cancelled: true, Card: unknownCard}, 1, 0},
		{"left", gamehost.Left{Card: unknownCard}, 0, 0},
		{"the old seat goes", gamehost.Left{Card: unknownCard, Conn: 9999}, 0, 1},
	} {
		f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2, FoundSeconds: time.Second})
		a := f.group("Alpha", "Bravo")[0]
		a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
		testutil.WaitFor(t, "Game Found!", func() bool { return f.mm.InGameFound() == 2 })
		a.Flush()
		c.left.Account, c.left.Match = a.account.ID, matchOf(f, a)
		f.gameLeft(c.left)
		got := a.Collect(2 * time.Second)
		if read := lines(got); len(read) != c.lines || c.lines == 1 && !strings.HasSuffix(read[0], line) {
			t.Errorf("%s: the player reads %q", c.name, read)
		}
		if n := len(messagesOf(got, jamgroups.Handoff, 20600)); n != c.handed {
			t.Errorf("%s: %d handoffs, want %d", c.name, n, c.handed)
		}
	}
}

// cancelledMeanwhile is a game host whose match is cancelled, and the lobby told, while the matchmaker takes its players out of other matches.
type cancelledMeanwhile struct {
	gamehost.GameHost
	cancel func()
	once   sync.Once
}

func (h *cancelledMeanwhile) Elsewhere(ctx context.Context, account uint64, id gamehost.MatchID) (*gamehost.PlayerInfo, error) {
	h.once.Do(h.cancel)
	return h.GameHost.Elsewhere(ctx, account, id)
}

// Catches: a match cancelled between its queue's pop and "Game Found!", which the matchmaker did not know as its players' yet.
func TestAMatchCancelledAsItsQueuePopsSendsNobodyThere(t *testing.T) {
	t.Parallel()
	for _, found := range []time.Duration{0, time.Second} {
		f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2, FoundSeconds: found})
		players := f.group("Alpha", "Bravo")
		a, b := players[0], players[1]
		f.h.Server.LockState()
		f.h.Server.Game = &cancelledMeanwhile{GameHost: f.h.Server.Game, cancel: func() {
			if err := f.h.Game.CancelMatch(context.Background(), b.account.ID, b.account.ID); err != nil {
				t.Error(err)
			}
			f.gameEvents()
		}}
		f.h.Server.UnlockState()
		a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
		a.Expect(jamgroups.Ranked, 36313)
		got := a.Collect(2 * time.Second)
		if n := len(messagesOf(got, jamgroups.Handoff, 20600)); n != 0 {
			t.Errorf("found for %v: the game is sent to the cancelled match", found)
		}
		if n := f.mm.InGameFound(); n != 0 {
			t.Errorf("found for %v: %d players are still in Game Found!", found, n)
		}
	}
}
