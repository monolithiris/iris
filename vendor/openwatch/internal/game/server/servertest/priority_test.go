// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/game/messages"
	"openwatch/internal/game/server"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
	"openwatch/internal/testutil"
)

// limited is a running server that takes so many matches at once.
func limited(t *testing.T, matches int, newMatch server.NewMatchFunc) (*server.Server, *messages.Codec) {
	t.Helper()
	codec, err := messages.Load(testutil.DataDir(t))
	if err != nil {
		t.Fatal(err)
	}
	s := server.New(server.Config{Host: "127.0.0.1", NewMatch: newMatch, Messages: codec, Log: logx.New(io.Discard),
		Capacity: server.Capacity{Cores: 100, MaxMatches: matches}})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	return s, codec
}

// makeMatch starts a match of these accounts; the first is an admin's when admin is set.
func makeMatch(ctx context.Context, s *server.Server, admin bool, rank *gamehost.Rank, accounts ...uint64) ([]gamehost.Handoff, error) {
	spec := fullSpec()
	spec.Priority = admin
	var players []gamehost.PlayerSpec
	for i, account := range accounts {
		players = append(players, gamehost.PlayerSpec{Account: account, Name: "P", Team: i % 2, Rank: rank, Admin: admin && i == 0})
	}
	return s.CreateMatch(ctx, spec, players, 7)
}

func mustMake(t *testing.T, s *server.Server, admin bool, accounts ...uint64) []gamehost.Handoff {
	t.Helper()
	handoffs, err := makeMatch(context.Background(), s, admin, nil, accounts...)
	if err != nil {
		t.Fatal(err)
	}
	return handoffs
}

// next is the server's next event of a kind the lobby acts on; a change of team is none of them.
func next(t *testing.T, s *server.Server) gamehost.Event {
	t.Helper()
	for {
		select {
		case ev := <-s.Events():
			if _, ok := ev.(gamehost.TeamChanged); !ok {
				return ev
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no event")
		}
	}
}

// quiet fails the test when the server tells the lobby of a cancel or a leave within a while.
func quiet(t *testing.T, s *server.Server) {
	t.Helper()
	for after := time.After(200 * time.Millisecond); ; {
		select {
		case ev := <-s.Events():
			if _, ok := ev.(gamehost.TeamChanged); !ok {
				t.Fatalf("%T %+v, want nothing", ev, ev)
			}
		case <-after:
			return
		}
	}
}

func cancelledFor(t *testing.T, s *server.Server, match gamehost.MatchID, accounts ...uint64) {
	t.Helper()
	ev, ok := next(t, s).(gamehost.Cancelled)
	if !ok || ev.Match != match || ev.Cheater != 0 || !slices.Equal(ev.Accounts, accounts) {
		t.Fatalf("%+v, want %v cancelled for an admin's with players %v", ev, match, accounts)
	}
}

func leftCancelled(t *testing.T, s *server.Server, match gamehost.MatchID, account uint64) {
	t.Helper()
	if ev, ok := next(t, s).(gamehost.Left); !ok || ev.Match != match || ev.Account != account || !ev.Cancelled || ev.Dropped {
		t.Fatalf("%+v, want %d out of %v, Cancelled", ev, account, match)
	}
}

// A full server starts an admin's match in the same call: another one is cancelled, not the competitive one, its players go home with a
// Left that counts for nobody, and it counts for nothing at once, though a game of it is still there. The next admin gets the competitive
// one, and the one after that nothing. Without priority the server refuses as before.
func TestAnAdminsMatchTakesTheRoomOfAnother(t *testing.T) {
	s, codec := limited(t, 2, (&servertest.Factory{}).NewMatch)
	ctx := context.Background()
	rankedOne, err := makeMatch(ctx, s, false, &gamehost.Rank{}, 1)
	if err != nil {
		t.Fatal(err)
	}
	other := mustMake(t, s, false, 11, 12)
	game := servertest.NewGame(t, codec, s.Port(), other[0])
	game.Connect()
	if ev, ok := next(t, s).(gamehost.Joined); !ok || ev.Account != 11 {
		t.Fatalf("%+v, want 11 joined", ev)
	}
	if _, err := makeMatch(ctx, s, false, nil, 21); !errors.Is(err, gamehost.ErrMatchLimit) {
		t.Fatalf("a match without priority: %v, want it refused", err)
	}
	quiet(t, s)

	first := mustMake(t, s, true, 900)
	cancelledFor(t, s, other[0].Match, 11, 12)
	leftCancelled(t, s, other[0].Match, 12) // its game had not connected
	if ids := game.IDsUntil(messages.LeaveGameID, 2*time.Second); !slices.Contains(ids, messages.LeaveGameID) {
		t.Fatalf("the game got %v, want it sent home", ids)
	}
	if _, err := s.JoinMatch(ctx, other[0].Match, []gamehost.PlayerSpec{{Account: 13}}); !errors.Is(err, gamehost.ErrMatchEnded) {
		t.Errorf("a join of the cancelled match: %v", err)
	}
	if err := s.RestartMatch(ctx, other[0].Match, fullSpec(), nil); !errors.Is(err, gamehost.ErrMatchEnded) {
		t.Errorf("a restart of the cancelled match: %v", err)
	}

	second := mustMake(t, s, true, 901) // the first game is still in its cancelled match
	cancelledFor(t, s, rankedOne[0].Match, 1)
	leftCancelled(t, s, rankedOne[0].Match, 1)
	game.Close()
	leftCancelled(t, s, other[0].Match, 11)

	if _, err := makeMatch(ctx, s, true, nil, 902); !errors.Is(err, gamehost.ErrMatchLimit) {
		t.Fatalf("a third admin beside two admins' matches: %v, want it refused", err)
	}
	quiet(t, s)
	for i, h := range [][]gamehost.Handoff{first, second} {
		if in, err := s.PlayerOf(ctx, 900+uint64(i)); err != nil || in == nil || in.Match != h[0].Match {
			t.Errorf("admin %d is in %+v (%v)", i, in, err)
		}
	}
}

// An admin who joined a match later protects it as one it was made for, until the admin leaves it.
func TestAnAdminWhoJoinedProtectsTheMatch(t *testing.T) {
	s, _ := limited(t, 1, (&servertest.Factory{}).NewMatch)
	ctx := context.Background()
	match := mustMake(t, s, false, 1)[0].Match
	if _, err := s.JoinMatch(ctx, match, []gamehost.PlayerSpec{{Account: 900, Admin: true, Team: gamehost.SpectatorTeam}}); err != nil {
		t.Fatal(err)
	}
	if _, err := makeMatch(ctx, s, true, nil, 901); !errors.Is(err, gamehost.ErrMatchLimit) {
		t.Fatalf("beside a match an admin watches: %v, want it refused", err)
	}
	quiet(t, s)
	if _, err := s.TakeOut(ctx, 900, match, "left"); err != nil {
		t.Fatal(err)
	}
	if ev, ok := next(t, s).(gamehost.Left); !ok || ev.Account != 900 || ev.Cancelled {
		t.Fatalf("%+v, want the admin out", ev)
	}
	mustMake(t, s, true, 901)
	cancelledFor(t, s, match, 1)
}

// An admin who starts a match from inside another (.map) leaves the old one: with nobody else in it, it is not cancelled. With others in
// it, they are sent home, and the admin's own game stays for the lobby to take out before its next match; one the lobby does not
// take goes home a while later.
func TestAnAdminStartsAMatchFromInsideAnother(t *testing.T) {
	s, _ := limited(t, 1, (&servertest.Factory{}).NewMatch)
	ctx := context.Background()
	alone := mustMake(t, s, true, 900, 901)[0].Match
	mixed := mustMake(t, s, true, 900, 901)[0].Match
	quiet(t, s)
	for _, account := range []uint64{900, 901} {
		if old, err := s.Elsewhere(ctx, account, mixed); err != nil || old == nil || old.Match != alone {
			t.Fatalf("%d is elsewhere in %+v (%v), want its old match", account, old, err)
		}
		if _, err := s.TakeOut(ctx, account, alone, "its queue match was found"); err != nil {
			t.Fatal(err)
		}
		if ev, ok := next(t, s).(gamehost.Left); !ok || ev.Match != alone || ev.Cancelled {
			t.Fatalf("%+v, want %d out of a match that was not cancelled", ev, account)
		}
	}
	if _, err := s.JoinMatch(ctx, mixed, []gamehost.PlayerSpec{{Account: 1}}); err != nil {
		t.Fatal(err)
	}

	last := mustMake(t, s, true, 900, 901)[0].Match
	cancelledFor(t, s, mixed, 900, 901, 1)
	leftCancelled(t, s, mixed, 1)
	quiet(t, s)
	if old, err := s.Elsewhere(ctx, 900, last); err != nil || old == nil || old.Match != mixed {
		t.Fatalf("the admin is elsewhere in %+v (%v), want the cancelled match", old, err)
	}
	if _, err := s.TakeOut(ctx, 900, mixed, "its queue match was found"); err != nil {
		t.Fatal(err)
	}
	leftCancelled(t, s, mixed, 900)
	began := time.Now()
	for time.Since(began) < 6*time.Second { // finishWait
		if in, _ := s.Elsewhere(ctx, 901, last); in == nil {
			leftCancelled(t, s, mixed, 901)
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Error("a player the lobby left in the cancelled match is still in it")
}

// A call that fails, or that nobody waits for any more when its match is made, cancels nothing and keeps no room; the next one cancels
// one match. Two admins at once cancel one each.
func TestAnAdminsCallCancelsNoMoreThanItsRoom(t *testing.T) {
	f := &servertest.Factory{}
	var fail error
	var slow time.Duration
	s, _ := limited(t, 3, func(spec gamehost.MapSpec, card uint64, onLeave func(server.Player)) (server.Match, error) {
		time.Sleep(slow) // matches are made one at a time
		if fail != nil {
			return nil, fail
		}
		return f.NewMatch(spec, card, onLeave)
	})
	for account := range uint64(3) {
		mustMake(t, s, false, account+1)
	}
	fail = errors.New("the test's failure")
	if _, err := makeMatch(context.Background(), s, true, nil, 900); !errors.Is(err, fail) {
		t.Fatalf("a match that cannot be made: %v", err)
	}
	quiet(t, s)
	fail, slow = nil, 100*time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := makeMatch(ctx, s, true, nil, 900); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a call that is given up on: %v", err)
	}
	quiet(t, s)
	if in, err := s.PlayerOf(context.Background(), 900); err != nil || in != nil {
		t.Errorf("the match nobody waited for runs: %+v %v", in, err)
	}

	errs := make(chan error)
	for i := range uint64(2) {
		go func() {
			_, err := makeMatch(context.Background(), s, true, nil, 900+i)
			errs <- err
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	cancels := map[gamehost.MatchID]bool{}
	for range 4 { // a cancel and a leave each
		if ev, ok := next(t, s).(gamehost.Cancelled); ok {
			cancels[ev.Match] = true
		}
	}
	quiet(t, s)
	if len(cancels) != 2 {
		t.Errorf("%d matches are cancelled for two admins", len(cancels))
	}
	if in, err := s.PlayerOf(context.Background(), 1); err != nil || in == nil {
		t.Errorf("the oldest match does not go on: %+v %v", in, err)
	}
}

// slowMatch is a match one of whose ticks takes block.
type slowMatch struct {
	*servertest.Match
	block *atomic.Int64
}

func (m slowMatch) Update(now float64, tick, every int) {
	time.Sleep(time.Duration(m.block.Swap(0)))
	m.Match.Update(now, tick, every)
}

// A call given up on while it waits for the other match's tick cancels nothing. Catches: an admin who gets no match and players who lose
// theirs for it.
func TestAnAdminsCallGivenUpOnBeforeTheCancelCancelsNothing(t *testing.T) {
	f := &servertest.Factory{}
	var block atomic.Int64
	made := 0
	s, _ := limited(t, 1, func(spec gamehost.MapSpec, card uint64, onLeave func(server.Player)) (server.Match, error) {
		m, err := f.NewMatch(spec, card, onLeave)
		if made++; made == 1 {
			return slowMatch{m.(*servertest.Match), &block}, err
		}
		block.Store(int64(time.Second))
		time.Sleep(50 * time.Millisecond) // the other match's long tick has begun
		return m, err
	})
	mustMake(t, s, false, 1)
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	if _, err := makeMatch(ctx, s, true, nil, 900); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a call that is given up on: %v", err)
	}
	time.Sleep(time.Second)
	quiet(t, s)
	if in, err := s.PlayerOf(context.Background(), 900); err != nil || in != nil {
		t.Errorf("the match nobody waited for runs: %+v %v", in, err)
	}
}

// The room of a match that was cancelled already, and whose last game is still leaving, is an admin's with no other cancel.
func TestAnAdminTakesTheRoomOfACancelledMatch(t *testing.T) {
	s, codec := limited(t, 2, (&servertest.Factory{}).NewMatch)
	ctx := context.Background()
	x := mustMake(t, s, false, 1)
	mustMake(t, s, false, 11, 12)
	servertest.NewGame(t, codec, s.Port(), x[0]).Connect()
	next(t, s) // joined
	if err := s.CancelMatch(ctx, 1, 9); err != nil {
		t.Fatal(err)
	}
	mustMake(t, s, true, 900)
	for after := time.After(4 * time.Second); ; { // the game leaves in LeaveGrace
		select {
		case ev := <-s.Events():
			if c, ok := ev.(gamehost.Cancelled); ok && c.Match != x[0].Match {
				t.Fatalf("%+v is cancelled too", c)
			}
			if left, ok := ev.(gamehost.Left); ok && left.Account == 1 {
				return
			}
		case <-after:
			t.Fatal("the game of the cancelled match did not leave")
		}
	}
}

// While an admin's match is made nobody joins the match it chose, and one that ends by its rules meanwhile is not cancelled.
func TestTheMatchChosenForAnAdminMeanwhile(t *testing.T) {
	f := &servertest.Factory{}
	var during func()
	s, codec := limited(t, 1, func(spec gamehost.MapSpec, card uint64, onLeave func(server.Player)) (server.Match, error) {
		if during != nil {
			during()
		}
		return f.NewMatch(spec, card, onLeave)
	})
	ctx := context.Background()
	x := mustMake(t, s, false, 1)
	servertest.NewGame(t, codec, s.Port(), x[0]).Connect()
	next(t, s) // joined
	during = func() {
		if _, err := s.JoinMatch(ctx, x[0].Match, []gamehost.PlayerSpec{{Account: 2}}); !errors.Is(err, gamehost.ErrMatchEnded) {
			t.Errorf("a join of the chosen match: %v", err)
		}
		if err := s.EndGame(ctx, 1, gamehost.GameDraw); err != nil {
			t.Error(err)
		}
	}
	mustMake(t, s, true, 900)
	for after := time.After(500 * time.Millisecond); ; {
		select {
		case ev := <-s.Events():
			if _, ok := ev.(gamehost.Cancelled); ok {
				t.Fatalf("%+v: the match was over", ev)
			}
		case <-after:
			return
		}
	}
}
