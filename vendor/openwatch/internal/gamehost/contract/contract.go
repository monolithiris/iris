// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package contract is one test suite for every gamehost.GameHost: the in-memory fake and the real game server.
// What the lobby can observe has to be the same in all of them.
package contract

import (
	"context"
	"errors"
	"math"
	"slices"
	"testing"
	"time"

	"openwatch/internal/game/guidname"
	"openwatch/internal/gamehost"
)

// Driver plays the part of the players' games, which a GameHost cannot do for itself.
type Driver interface {
	// Connect makes the account's game connect to its match; the host reports a Joined event.
	Connect(account uint64)
	// Disconnect makes the account's game close; the host reports a Left event.
	Disconnect(account uint64)
}

// Setup returns a fresh host and its driver. Cleanup is registered with t.
type Setup func(t *testing.T) (gamehost.GameHost, Driver)

var versus = gamehost.MapSpec{
	MapGUID: guidname.MapPracticeRange, ModeGUID: guidname.ModeControl, ModeName: "Control", TeamSizes: [2]int{2, 2},
}

func player(account uint64, team, role int) gamehost.PlayerSpec {
	return gamehost.PlayerSpec{Account: account, Name: "Player", Hero: guidname.HeroSymmetra, Team: team, Role: role}
}

// Run runs the suite against hosts made by setup.
func Run(t *testing.T, setup Setup) {
	scenarios := []struct {
		name string
		run  func(*testing.T, gamehost.GameHost, Driver)
	}{
		{"info says where games go", info},
		{"create match gives one handoff per player", createMatch},
		{"player of and elsewhere", playerOf},
		{"join match", joinMatch},
		{"open matches", openMatches},
		{"lineup", lineup},
		{"connect and disconnect report events", events},
		{"take out", takeOut},
		{"send home", sendHome},
		{"switch hero and skin changed", heroes},
		{"change team", changeTeam},
		{"release handoff", releaseHandoff},
		{"snapshot", snapshot},
		{"test commands", testCommands},
		{"end game", endGame},
		{"cancel match", cancelMatch},
	}
	for _, s := range scenarios {
		t.Run(s.name, func(t *testing.T) {
			host, driver := setup(t)
			s.run(t, host, driver)
		})
	}
}

func timeout(t *testing.T) context.Context {
	t.Helper()
	c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	t.Cleanup(cancel)
	return c
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func nextEvent(t *testing.T, h gamehost.GameHost) gamehost.Event {
	t.Helper()
	select {
	case e, ok := <-h.Events():
		if !ok {
			t.Fatal("the event stream ended")
		}
		return e
	case <-time.After(5 * time.Second):
		t.Fatal("no event arrived")
	}
	return nil
}

func create(t *testing.T, h gamehost.GameHost, card uint64, players ...gamehost.PlayerSpec) []gamehost.Handoff {
	t.Helper()
	handoffs, err := h.CreateMatch(timeout(t), versus, players, card)
	check(t, err)
	return handoffs
}

func info(t *testing.T, h gamehost.GameHost, _ Driver) {
	got, err := h.Info(timeout(t))
	check(t, err)
	if got.Host == "" || got.Port == 0 {
		t.Fatalf("info %+v", got)
	}
}

func createMatch(t *testing.T, h gamehost.GameHost, _ Driver) {
	handoffs := create(t, h, 7, player(1, 0, 0), player(2, 1, 0))
	if len(handoffs) != 2 {
		t.Fatalf("%d handoffs for 2 players", len(handoffs))
	}
	if handoffs[0].Conn == handoffs[1].Conn {
		t.Error("two players share a connection id")
	}
	if handoffs[0].Match != handoffs[1].Match {
		t.Error("the players are in different matches")
	}
	for i, ho := range handoffs {
		if ho.KeyIn == (gamehost.Key{}) || ho.KeyOut == (gamehost.Key{}) || ho.KeyIn == ho.KeyOut {
			t.Errorf("handoff %d has bad keys", i)
		}
	}
}

func playerOf(t *testing.T, h gamehost.GameHost, _ Driver) {
	first := create(t, h, 7, player(1, 0, 0))
	got, err := h.PlayerOf(timeout(t), 1)
	check(t, err)
	if got == nil || got.Account != 1 || got.Match != first[0].Match || got.Name != "Player" || !got.Waiting { // its game has not connected
		t.Fatalf("player %+v", got)
	}
	if none, err := h.PlayerOf(timeout(t), 99); err != nil || none != nil {
		t.Fatalf("an unknown account has a player: %+v %v", none, err)
	}

	// Elsewhere: only a match other than the one named counts.
	if same, err := h.Elsewhere(timeout(t), 1, first[0].Match); err != nil || same != nil {
		t.Fatalf("the account's own match is not elsewhere: %+v %v", same, err)
	}
	other, err := h.Elsewhere(timeout(t), 1, gamehost.MatchID{1, 1})
	check(t, err)
	if other == nil || other.Match != first[0].Match {
		t.Fatalf("elsewhere %+v", other)
	}
}

func joinMatch(t *testing.T, h gamehost.GameHost, _ Driver) {
	first := create(t, h, 7, player(1, 0, 0))
	more, err := h.JoinMatch(timeout(t), first[0].Match, []gamehost.PlayerSpec{player(2, 1, 0), player(3, 1, 0)})
	check(t, err)
	if len(more) != 2 || more[0].Match != first[0].Match {
		t.Fatalf("join gave %+v", more)
	}
	if got, err := h.PlayerOf(timeout(t), 3); err != nil || got == nil || got.Match != first[0].Match {
		t.Fatalf("the joined player is not in the match: %+v %v", got, err)
	}
	if _, err := h.JoinMatch(timeout(t), gamehost.MatchID{123, 456}, nil); !errors.Is(err, gamehost.ErrMatchEnded) {
		t.Fatalf("joining a match that does not exist: %v", err)
	}
}

func openMatches(t *testing.T, h gamehost.GameHost, _ Driver) {
	first := create(t, h, 7, player(1, 0, 2))
	create(t, h, 8, player(2, 0, 0)) // another queue card

	rooms, err := h.OpenMatches(timeout(t), 7)
	check(t, err)
	if len(rooms) != 1 || rooms[0].Match != first[0].Match {
		t.Fatalf("rooms %+v", rooms)
	}
	if got := rooms[0].Free; len(got) != 2 || got[0] != 1 || got[1] != 2 {
		t.Errorf("free places %v, want [1 2]", got)
	}
	if got := rooms[0].Roles; len(got) != 2 || got[0][2] != 1 || len(got[1]) != 0 {
		t.Errorf("roles %v", got)
	}
	if got := rooms[0].Accounts; len(got) != 2 || len(got[0]) != 1 || got[0][0] != 1 || len(got[1]) != 0 {
		t.Errorf("accounts %v, want [[1] []]", got)
	}
	if none, err := h.OpenMatches(timeout(t), 0); err != nil || len(none) != 0 {
		t.Errorf("card 0 lists matches: %+v %v", none, err)
	}

	_, err = h.JoinMatch(timeout(t), first[0].Match, []gamehost.PlayerSpec{player(3, 0, 0), player(4, 1, 0), player(5, 1, 0)})
	check(t, err)
	if full, err := h.OpenMatches(timeout(t), 7); err != nil || len(full) != 0 {
		t.Errorf("a full match is open: %+v %v", full, err)
	}
}

func lineup(t *testing.T, h gamehost.GameHost, _ Driver) {
	handoffs := create(t, h, 7, player(1, 0, 2), player(2, 1, 1))
	got, err := h.Lineup(timeout(t), handoffs[0].Match)
	check(t, err)
	if len(got) != 2 || got[0].Account != 1 || got[0].Team != 0 || got[0].Role != 2 || got[1].Account != 2 || got[1].Team != 1 {
		t.Fatalf("lineup %+v", got)
	}
	if none, err := h.Lineup(timeout(t), gamehost.MatchID{9, 9}); err != nil || len(none) != 0 {
		t.Fatalf("an unknown match has a lineup: %+v %v", none, err)
	}
}

func events(t *testing.T, h gamehost.GameHost, d Driver) {
	ranked := player(1, 0, 0)
	ranked.Rank = &gamehost.Rank{Rating: 2500, Tier: 3}
	handoffs := create(t, h, 7, ranked, player(2, 1, 0))

	d.Connect(1)
	joined, ok := nextEvent(t, h).(gamehost.Joined)
	if !ok || joined.Account != 1 || joined.Match != handoffs[0].Match || !joined.Ranked || joined.Card != 7 {
		t.Fatalf("joined %+v", joined)
	}

	d.Disconnect(1)
	left, ok := nextEvent(t, h).(gamehost.Left)
	if !ok || left.Account != 1 || left.Match != handoffs[0].Match || !left.Ranked || left.Card != 7 {
		t.Fatalf("left %+v", left)
	}
	if got, err := h.PlayerOf(timeout(t), 1); err != nil || got != nil {
		t.Fatalf("a player that left is still in the match: %+v %v", got, err)
	}
}

func takeOut(t *testing.T, h gamehost.GameHost, d Driver) {
	handoffs := create(t, h, 7, player(1, 0, 0), player(2, 1, 0))
	match := handoffs[0].Match
	d.Connect(1)
	nextEvent(t, h) // Joined

	outcome, err := h.TakeOut(timeout(t), 1, match, "queue match found")
	check(t, err)
	if outcome != "sent to the menu" {
		t.Errorf("a connected player: %q", outcome)
	}
	if going, err := h.GoingHome(timeout(t), 1, match); err != nil || !going {
		t.Errorf("going home: %v %v", going, err)
	}
	if going, err := h.GoingHome(timeout(t), 2, match); err != nil || going {
		t.Errorf("a player nobody sent home is going home: %v %v", going, err)
	}

	// A game that never connected leaves at once.
	outcome, err = h.TakeOut(timeout(t), 2, match, "queue match found")
	check(t, err)
	if outcome != "left before its game connected" {
		t.Errorf("a player whose game has not connected: %q", outcome)
	}
	if left, ok := nextEvent(t, h).(gamehost.Left); !ok || left.Account != 2 {
		t.Errorf("no Left event for it: %+v", left)
	}
	if got, err := h.PlayerOf(timeout(t), 2); err != nil || got != nil {
		t.Errorf("still in the match: %+v %v", got, err)
	}
}

func sendHome(t *testing.T, h gamehost.GameHost, d Driver) {
	create(t, h, 7, player(1, 0, 0), player(2, 1, 0))
	d.Connect(1)
	nextEvent(t, h)
	d.Connect(2)
	nextEvent(t, h)

	if n, err := h.SendHome(timeout(t), 99); err != nil || n != 0 {
		t.Errorf("an unknown account: %d %v", n, err)
	}
	if n, err := h.SendHome(timeout(t), 1); err != nil || n != 1 {
		t.Errorf("one account: %d %v", n, err)
	}
	if n, err := h.SendAllHome(timeout(t)); err != nil || n != 2 {
		t.Errorf("everyone: %d %v", n, err)
	}
}

func heroes(t *testing.T, h gamehost.GameHost, d Driver) {
	create(t, h, 7, player(1, 0, 0))

	// A game that has not connected has no hero to switch and no skin to change.
	if ok, err := h.SwitchHero(timeout(t), 1, guidname.HeroGenji); err != nil || ok {
		t.Errorf("switch before connect: %v %v", ok, err)
	}
	if ok, err := h.SkinChanged(timeout(t), 1, guidname.HeroSymmetra, gamehost.Skin{Theme: 3}); err != nil || ok {
		t.Errorf("skin before connect: %v %v", ok, err)
	}

	d.Connect(1)
	nextEvent(t, h)
	if ok, err := h.SkinChanged(timeout(t), 1, guidname.HeroSymmetra, gamehost.Skin{Theme: 3, Golden: true}); err != nil || !ok {
		t.Errorf("skin of the hero being played: %v %v", ok, err)
	}
	if ok, err := h.SkinChanged(timeout(t), 1, guidname.HeroGenji, gamehost.Skin{Theme: 1}); err != nil || ok {
		t.Errorf("skin of another hero: %v %v", ok, err)
	}
	if ok, err := h.SwitchHero(timeout(t), 1, guidname.HeroGenji); err != nil || !ok {
		t.Errorf("switch after connect: %v %v", ok, err)
	}
	if ok, err := h.SwitchHero(timeout(t), 99, guidname.HeroGenji); err != nil || ok {
		t.Errorf("switch of an unknown account: %v %v", ok, err)
	}
}

// changeTeam: only a player whose game is connected changes team, only to team 0 or 1, and the lineup shows it.
func changeTeam(t *testing.T, h gamehost.GameHost, d Driver) {
	handoffs := create(t, h, 7, player(1, 0, 0), player(2, 1, 0))
	if err := h.ChangeTeam(timeout(t), 1, 1); !errors.Is(err, gamehost.ErrNotPlaying) {
		t.Errorf("change before connect: got %v, want %v", err, gamehost.ErrNotPlaying)
	}
	d.Connect(1)
	nextEvent(t, h)
	for _, c := range []struct {
		name    string
		account uint64
		team    int
		want    error
	}{
		{"an unknown account", 99, 1, gamehost.ErrNotPlaying},
		{"a third team", 1, 2, gamehost.ErrNoTeam},
		{"a negative team", 1, -1, gamehost.ErrNoTeam},
		{"to team 1", 1, 1, nil},
	} {
		if err := h.ChangeTeam(timeout(t), c.account, c.team); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
	got, err := h.Lineup(timeout(t), handoffs[0].Match)
	check(t, err)
	if len(got) != 2 || got[0].Account != 1 || got[0].Team != 1 {
		t.Fatalf("got lineup %+v, want account 1 on team 1", got)
	}
}

func releaseHandoff(t *testing.T, h gamehost.GameHost, _ Driver) {
	handoffs := create(t, h, 7, player(1, 0, 0), player(2, 1, 0))
	check(t, h.ReleaseHandoff(timeout(t), handoffs[0].Conn))
	left, ok := nextEvent(t, h).(gamehost.Left)
	if !ok || left.Account != 1 {
		t.Fatalf("releasing a seat should make its player leave: %+v", left)
	}
	if got, err := h.PlayerOf(timeout(t), 1); err != nil || got != nil {
		t.Errorf("still in the match: %+v %v", got, err)
	}
	// Releasing it again, or a connection nobody has, is harmless.
	check(t, h.ReleaseHandoff(timeout(t), handoffs[0].Conn))
	check(t, h.ReleaseHandoff(timeout(t), 123456))
}

func snapshot(t *testing.T, h gamehost.GameHost, d Driver) {
	handoffs := create(t, h, 7, player(1, 0, 0), player(2, 1, 0))
	d.Connect(1)
	nextEvent(t, h)

	got, err := h.Snapshot(timeout(t))
	check(t, err)
	if len(got) != 1 || got[0].Label != handoffs[0].Match.Label() || got[0].Match != handoffs[0].Match || got[0].Card != 7 ||
		len(got[0].Players) != 2 {
		t.Fatalf("snapshot %+v", got)
	}
	states := map[string]string{}
	for _, p := range got[0].Players {
		states[p.Name] = p.State
	}
	if got[0].Players[0].State != "playing" {
		t.Errorf("a connected player is %q, want playing", got[0].Players[0].State)
	}
	if got[0].Players[1].State == "playing" {
		t.Errorf("a player whose game has not connected is playing")
	}
	_ = states
}

// testCommands: the test commands reach only a player whose game is connected; the bots of a match are capped at
// MaxBots and go with the player who spawned them.
func testCommands(t *testing.T, h gamehost.GameHost, d Driver) {
	handoffs := create(t, h, 7, player(1, 0, 0), player(2, 1, 0))
	if _, err := h.FillUltimate(timeout(t), 1, 1); !errors.Is(err, gamehost.ErrNotPlaying) {
		t.Errorf("ultimate before connect: %v", err)
	}
	if _, err := h.SetRemainingTime(timeout(t), 1, 8); !errors.Is(err, gamehost.ErrNotPlaying) {
		t.Errorf("remaining time before connect: %v", err)
	}
	if _, err := h.SpawnBot(timeout(t), 1, guidname.HeroGenji); !errors.Is(err, gamehost.ErrNotPlaying) {
		t.Errorf("bot before connect: %v", err)
	}
	if _, err := h.RemoveBots(timeout(t), 1); !errors.Is(err, gamehost.ErrNotPlaying) {
		t.Errorf("remove bots before connect: %v", err)
	}
	if _, err := h.Puppet(timeout(t), 1); !errors.Is(err, gamehost.ErrNotPlaying) {
		t.Errorf("puppet before connect: %v", err)
	}
	if _, err := h.RemoveBot(timeout(t), 1); !errors.Is(err, gamehost.ErrNotPlaying) {
		t.Errorf("remove a bot before connect: %v", err)
	}
	d.Connect(1)
	nextEvent(t, h)
	d.Connect(2)
	nextEvent(t, h)

	for _, share := range []float64{-0.1, 1.5, math.NaN()} {
		if _, err := h.FillUltimate(timeout(t), 1, share); !errors.Is(err, gamehost.ErrShare) {
			t.Errorf("share %v: %v", share, err)
		}
	}
	for _, seconds := range []float64{0, -1, gamehost.MaxPhaseSeconds + 1, math.NaN(), math.Inf(1)} {
		if _, err := h.SetRemainingTime(timeout(t), 1, seconds); !errors.Is(err, gamehost.ErrSeconds) {
			t.Errorf("remaining time %v: %v", seconds, err)
		}
	}
	if _, err := h.FillUltimate(timeout(t), 99, 1); !errors.Is(err, gamehost.ErrNotPlaying) {
		t.Errorf("ultimate of an unknown account: %v", err)
	}
	if got, err := h.FillUltimate(timeout(t), 1, 1); err != nil || got.Charge != got.Cost || got.Cost <= 0 {
		t.Errorf("a full ultimate: %+v %v", got, err)
	}

	if _, err := h.SpawnBot(timeout(t), 1, 0); !errors.Is(err, gamehost.ErrUnknownHero) {
		t.Errorf("a bot of no hero: %v", err)
	}
	if _, err := h.Puppet(timeout(t), 1); !errors.Is(err, gamehost.ErrNoBot) {
		t.Errorf("puppet with no bot: %v", err)
	}
	if _, err := h.RemoveBot(timeout(t), 1); !errors.Is(err, gamehost.ErrNoBot) {
		t.Errorf("remove a bot with none: %v", err)
	}
	if _, err := h.SpawnBot(timeout(t), 1, guidname.HeroGenji, gamehost.BotOptions{Team: 7}); !errors.Is(err, gamehost.ErrBotTeam) {
		t.Errorf("a team no host knows: %v", err)
	}
	if _, err := h.SpawnBot(timeout(t), 1, guidname.HeroGenji, gamehost.BotOptions{}, gamehost.BotOptions{}); !errors.Is(err, gamehost.ErrBotTeam) {
		t.Errorf("two sets of options: %v", err)
	}
	// a bot of the player's own team that the player steers from the start: the same call gives it back, then takes it
	steered, err := h.SpawnBot(timeout(t), 1, guidname.HeroGenji, gamehost.BotOptions{Team: gamehost.BotSelf, Puppet: true})
	if err != nil || steered.Name == "" {
		t.Fatalf("a steered bot: %+v %v", steered, err)
	}
	if got, err := h.Puppet(timeout(t), 1); err != nil || got.Active {
		t.Errorf("the first puppet call gives the control back: %+v %v", got, err)
	}
	if got, err := h.Puppet(timeout(t), 1); err != nil || !got.Active || got.Bot.Entity != steered.Entity {
		t.Errorf("the second puppet call steers the bot again: %+v %v", got, err)
	}
	if got, err := h.RemoveBot(timeout(t), 1); err != nil || got.Entity != steered.Entity {
		t.Errorf("the steered bot is the one removed: %+v %v", got, err)
	}
	for i := 0; i < gamehost.MaxBots; i++ {
		bot, err := h.SpawnBot(timeout(t), 1, guidname.HeroGenji)
		if err != nil || bot.Name == "" || bot.Match != handoffs[0].Match {
			t.Fatalf("bot %d: %+v %v", i, bot, err)
		}
	}
	if _, err := h.SpawnBot(timeout(t), 2, guidname.HeroSymmetra); !errors.Is(err, gamehost.ErrTooManyBots) {
		t.Errorf("a bot past the most a match holds: %v", err)
	}
	if n, err := h.RemoveBots(timeout(t), 2); err != nil || n != 0 {
		t.Errorf("another player's bots were taken: %d %v", n, err)
	}
	if n, err := h.RemoveBots(timeout(t), 1); err != nil || n != gamehost.MaxBots {
		t.Errorf("remove bots: %d %v", n, err)
	}
	if n, err := h.RemoveBots(timeout(t), 1); err != nil || n != 0 {
		t.Errorf("remove bots again: %d %v", n, err)
	}

	// A player's bots go when the player leaves: the match takes as many again.
	if _, err := h.SpawnBot(timeout(t), 1, guidname.HeroGenji); err != nil {
		t.Fatal(err)
	}
	d.Disconnect(1)
	nextEvent(t, h)
	for i := 0; i < gamehost.MaxBots; i++ {
		if _, err := h.SpawnBot(timeout(t), 2, guidname.HeroSymmetra); err != nil {
			t.Fatalf("bot %d after the other player left: %v", i, err)
		}
	}
	if _, err := h.SpawnBot(timeout(t), 1, guidname.HeroGenji); !errors.Is(err, gamehost.ErrNotPlaying) {
		t.Errorf("a bot for a player who left: %v", err)
	}
}

// endGame: only a player whose game is connected ends its match, once; the players stay in it for its end.
func endGame(t *testing.T, h gamehost.GameHost, d Driver) {
	create(t, h, 7, player(1, 0, 0), player(2, 1, 0))
	if err := h.EndGame(timeout(t), 1, gamehost.GameVictory); !errors.Is(err, gamehost.ErrNotPlaying) {
		t.Errorf("before connect: got %v, want %v", err, gamehost.ErrNotPlaying)
	}
	d.Connect(1)
	nextEvent(t, h)
	check(t, h.EndGame(timeout(t), 1, gamehost.GameVictory))
	if err := h.EndGame(timeout(t), 1, gamehost.GameDraw); !errors.Is(err, gamehost.ErrMatchEnded) {
		t.Errorf("a match that is over: got %v, want %v", err, gamehost.ErrMatchEnded)
	}
	if err := h.CancelMatch(timeout(t), 1, 9); !errors.Is(err, gamehost.ErrMatchEnded) {
		t.Errorf("the cancel of a match that is over: got %v, want %v", err, gamehost.ErrMatchEnded)
	}
	if got, err := h.PlayerOf(timeout(t), 1); err != nil || got == nil {
		t.Errorf("the player left at the game over: %+v %v", got, err)
	}
}

// cancelMatch: the Cancelled names every player still in the match and comes first, then each one leaves with a Left that counts
// for nobody: at once when its game has not connected, else when the game goes. The match takes no one new.
func cancelMatch(t *testing.T, h gamehost.GameHost, d Driver) {
	handoffs := create(t, h, 7, player(1, 0, 0), player(2, 1, 0), player(3, 1, 0))
	match := handoffs[0].Match
	d.Connect(1)
	nextEvent(t, h)
	d.Connect(3)
	nextEvent(t, h)
	d.Disconnect(3)
	nextEvent(t, h)
	if err := h.CancelMatch(timeout(t), 99, 9); !errors.Is(err, gamehost.ErrNotPlaying) {
		t.Errorf("an unknown account: got %v, want %v", err, gamehost.ErrNotPlaying)
	}
	if err := h.CancelMatch(timeout(t), 3, 9); !errors.Is(err, gamehost.ErrNotPlaying) {
		t.Errorf("a player who left: got %v, want %v", err, gamehost.ErrNotPlaying)
	}
	check(t, h.CancelMatch(timeout(t), 2, 9)) // its game has not connected: it has a seat all the same
	if ev, ok := nextEvent(t, h).(gamehost.Cancelled); !ok || ev.Match != match || ev.Cheater != 9 || !slices.Equal(ev.Accounts, []uint64{1, 2}) {
		t.Fatalf("the first event is %+v, want the match cancelled for 9 with players 1 and 2", ev)
	}
	if left, ok := nextEvent(t, h).(gamehost.Left); !ok || left.Account != 2 || !left.Cancelled {
		t.Errorf("the player who had not connected: %+v", left)
	}
	if home, err := h.GoingHome(timeout(t), 1, match); err != nil || !home {
		t.Errorf("the connected player is not sent home: %v %v", home, err)
	}
	if err := h.CancelMatch(timeout(t), 1, 9); !errors.Is(err, gamehost.ErrMatchEnded) {
		t.Errorf("a second cancel: got %v, want %v", err, gamehost.ErrMatchEnded)
	}
	if _, err := h.JoinMatch(timeout(t), match, []gamehost.PlayerSpec{player(4, 0, 0)}); !errors.Is(err, gamehost.ErrMatchEnded) {
		t.Errorf("a join of a cancelled match: got %v, want %v", err, gamehost.ErrMatchEnded)
	}
	d.Disconnect(1)
	if left, ok := nextEvent(t, h).(gamehost.Left); !ok || left.Account != 1 || !left.Cancelled {
		t.Errorf("the player sent home: %+v", left)
	}

	// A player on its way from one match to the next has a seat in both.
	create(t, h, 7, player(5, 0, 0))
	create(t, h, 7, player(5, 0, 0))
	check(t, h.CancelMatch(timeout(t), 5, 5))
	if got, err := h.PlayerOf(timeout(t), 5); err != nil || got != nil {
		t.Errorf("a seat is left after the cancel: %+v %v", got, err)
	}
}
