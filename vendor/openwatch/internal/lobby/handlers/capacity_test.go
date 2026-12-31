// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package handlers_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/catalog"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
	"openwatch/internal/jamgroups"
	"openwatch/internal/lobby/lobbytest"
	"openwatch/internal/lobby/matchmaker"
	"openwatch/internal/testutil"
)

// fullHost is a game server that refuses matches with the error it is given.
type fullHost struct {
	gamehost.GameHost
	mu    sync.Mutex
	err   error
	calls int
}

func (h *fullHost) CreateMatch(context.Context, gamehost.MapSpec, []gamehost.PlayerSpec, uint64) ([]gamehost.Handoff, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls++
	return nil, h.err
}

func (h *fullHost) tried() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.calls
}

func (h *fullHost) answer(err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.err = err
}

var atCapacity = fmt.Errorf("%w: test", gamehost.ErrAtCapacity)

// A player who asks for a match the machine cannot hold reads why, instead of nothing happening.
func TestARefusedMatchTellsItsPlayerWhy(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{})
	a := f.login("Alpha")
	f.h.Server.Game = &fullHost{GameHost: f.h.Server.Game, err: atCapacity}
	ticket := &matchmaker.Ticket{Party: f.h.Server.Social.PartyOf(a.account), Members: []matchmaker.Member{{Account: a.account}}}
	game := catalog.GameMap{Name: "Test", MapGUID: 1, ModeGUID: 1, ModeName: "Test", TeamSizes: [2]int{6, 6}}
	err := f.mm.Start(game, &matchmaker.Roster{Teams: [][]matchmaker.Seat{{{Ticket: ticket, Account: a.account}}, nil}}, 0)
	if !errors.Is(err, gamehost.ErrAtCapacity) {
		t.Fatalf("Start: %v", err)
	}
	if text := serverChatText(t, a.Expect(jamgroups.ChatIn, 20400).Value); !strings.Contains(text, "full") {
		t.Errorf("the player reads %q", text)
	}
}

// Players whose queue match failed for any other reason stay in the queue as well, read that it failed, and start once the host makes it.
func TestAFailedQueueMatchKeepsItsPlayersSearching(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 1})
	a := f.login("Alpha")
	host := &fullHost{GameHost: f.h.Server.Game, err: context.DeadlineExceeded}
	f.h.Server.Game = host
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
	a.Expect(jamgroups.Queue, 44201)
	if text := jamcodec.StringAt(a.Expect(jamgroups.ChatIn, 20400).Value, "+0x100"); !strings.Contains(text, "queue") || strings.Contains(text, "full") {
		t.Errorf("the player reads %q", text)
	}
	if got := f.mm.Searching(); got != 1 {
		t.Fatalf("%d parties search after the failure", got)
	}
	host.answer(nil)
	f.h.Server.LockState()
	f.mm.Retry(unknownCard)
	f.h.Server.UnlockState()
	testutil.WaitFor(t, "the match of the next try", func() bool { return f.mm.Searching() == 0 })
}

// Players whose queue found a match the machine cannot hold stay in the queue, are told once, and are placed again without anything
// else having to happen.
func TestARefusedQueueKeepsItsPlayersAndTriesAgain(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 1})
	a := f.login("Alpha")
	host := &fullHost{GameHost: f.h.Server.Game, err: atCapacity}
	f.h.Server.Game = host
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
	a.Expect(jamgroups.Queue, 44201)
	testutil.WaitFor(t, "the first try", func() bool { return host.tried() >= 1 })
	if text := jamcodec.StringAt(a.Expect(jamgroups.ChatIn, 20400).Value, "+0x100"); !strings.Contains(text, "queue") {
		t.Errorf("the player reads %q", text)
	}
	if got := f.mm.Searching(); got != 1 {
		t.Fatalf("%d parties search after the refusal", got)
	}
	testutil.WaitFor(t, "the second try", func() bool { return host.tried() >= 2 })
	for _, r := range a.Collect(100 * time.Millisecond) {
		if r.ID == 20400 {
			t.Errorf("told again: %q", jamcodec.StringAt(r.Value, "+0x100"))
		}
	}
	host.answer(nil)
	testutil.WaitFor(t, "the last try", func() bool { return f.mm.Searching() == 0 })
}

// heldHost is a game server whose calls of the kinds in gates wait until the test closes their gate, and which keeps what it made and
// what came back.
type heldHost struct {
	gamehost.GameHost
	gates map[string]chan struct{}
	came  chan string // a call that reached its gate

	noRooms bool // OpenMatches finds none, so that each match is a new one

	mu       sync.Mutex
	fail     error // what CreateMatch answers, past its gate
	panics   bool  // CreateMatch panics, once
	creating int
	most     int // the most calls of CreateMatch at once
	made     []gamehost.Handoff
	released []uint64
}

func (h *heldHost) gate(call string) {
	if gate := h.gates[call]; gate != nil {
		h.came <- call
		<-gate
	}
}

func (h *heldHost) OpenMatches(ctx context.Context, card uint64) ([]gamehost.RoomInfo, error) {
	h.gate("open")
	if h.noRooms {
		return nil, nil
	}
	return h.GameHost.OpenMatches(ctx, card)
}

func (h *heldHost) JoinMatch(ctx context.Context, id gamehost.MatchID, players []gamehost.PlayerSpec) ([]gamehost.Handoff, error) {
	h.gate("join")
	handoffs, err := h.GameHost.JoinMatch(ctx, id, players)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.made = append(h.made, handoffs...)
	return handoffs, err
}

func (h *heldHost) Elsewhere(ctx context.Context, account uint64, id gamehost.MatchID) (*gamehost.PlayerInfo, error) {
	h.gate("elsewhere")
	return h.GameHost.Elsewhere(ctx, account, id)
}

func (h *heldHost) CreateMatch(ctx context.Context, spec gamehost.MapSpec, players []gamehost.PlayerSpec, card uint64) ([]gamehost.Handoff, error) {
	h.mu.Lock()
	h.creating++
	h.most = max(h.most, h.creating)
	h.mu.Unlock()
	h.gate("create")
	h.mu.Lock()
	defer h.mu.Unlock()
	h.creating--
	if h.panics {
		h.panics = false
		panic("the test's panic")
	}
	if h.fail != nil {
		return nil, h.fail
	}
	handoffs, err := h.GameHost.CreateMatch(ctx, spec, players, card)
	h.made = append(h.made, handoffs...)
	return handoffs, err
}

func (h *heldHost) ReleaseHandoff(ctx context.Context, conn uint64) error {
	h.mu.Lock()
	h.released = append(h.released, conn)
	h.mu.Unlock()
	return h.GameHost.ReleaseHandoff(ctx, conn)
}

func (h *heldHost) given() []uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.released)
}

// hold puts a heldHost with gates for these calls before the fixture's game server. The test closes each gate.
func hold(f *fixture, calls ...string) *heldHost {
	h := &heldHost{GameHost: f.h.Server.Game, gates: map[string]chan struct{}{}, came: make(chan string, 16)}
	for _, call := range calls {
		h.gates[call] = make(chan struct{})
	}
	f.h.Server.Game = h
	return h
}

func (h *heldHost) reached(t *testing.T, call string) {
	t.Helper()
	select {
	case got := <-h.came:
		if got != call {
			t.Fatalf("the call at its gate is %s, not %s", got, call)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("no call reached the gate of %s", call)
	}
}

// stateFree fails the test when the lobby's state lock stays taken: every player's chat, party and login waits for it.
func (f *fixture) stateFree() {
	f.t.Helper()
	free := make(chan struct{})
	go func() {
		f.h.Server.LockState()
		f.h.Server.UnlockState()
		close(free)
	}()
	select {
	case <-free:
	case <-time.After(5 * time.Second):
		f.t.Fatal("the state lock is held during a call to the game server")
	}
}

func (a *player) enterQueue() {
	a.Send(jamgroups.Matchmake, 44100, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
}

func (a *player) cancelQueue() {
	a.Send(jamgroups.Matchmake, 44102, jamcodec.Message{"+0x78": lobbytest.QueueKey(unknownCard)})
	a.Flush()
}

// handoffs are the 20600s among the messages.
func handoffs(got []lobbytest.Received) int { return len(messagesOf(got, jamgroups.Handoff, 20600)) }

// No call of a queue pop to the game server holds the state lock: a login goes through while it waits.
func TestAQueuePopsCallsHoldNoOtherPlayer(t *testing.T) {
	t.Parallel()
	for _, call := range []string{"open", "create", "join", "elsewhere"} {
		t.Run(call, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, matchmaker.Settings{MinimumPlayers: 1})
			a := f.login("Alpha")
			if call == "join" { // a match with room for the next one
				a.enterQueue()
				a.Expect(jamgroups.Handoff, 20600)
				a = f.login("Delta")
			}
			h := hold(f, call)
			a.enterQueue()
			h.reached(t, call)
			f.stateFree()
			f.login("Bravo")
			close(h.gates[call])
			a.Expect(jamgroups.Handoff, 20600)
		})
	}
}

// Searches that come while a match is being made are one mark for the pop, however many matches' players they are: every match they
// fill starts, with nothing else having to happen.
func TestSearchesDuringAPopStartEveryMatchTheyFill(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	a, b := f.login("Alpha"), f.login("Bravo")
	h := hold(f, "create")
	h.noRooms = true
	a.enterQueue()
	b.enterQueue()
	h.reached(t, "create")
	// two full rosters' worth: one pass of the pop seats 12 of them
	var during []*player
	for i := range 24 {
		p := f.login(fmt.Sprintf("Player%c%c", 'A'+i/26, 'A'+i%26))
		p.enterQueue()
		p.Flush()
		during = append(during, p)
	}
	close(h.gates["create"])
	for _, p := range append(during, a, b) {
		p.Expect(jamgroups.Handoff, 20600)
	}
	if got := f.mm.Searching(); got != 0 {
		t.Errorf("%d parties still search", got)
	}
}

// A player who cancels while the match is being made is not sent, and its seat goes back. Nothing puts it in the queue again.
func TestACancelWhileTheMatchIsMadeGivesTheSeatBack(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 1})
	a := f.login("Alpha")
	h := hold(f, "create")
	a.enterQueue()
	h.reached(t, "create")
	a.cancelQueue()
	testutil.WaitFor(t, "the search's end", func() bool { return f.mm.Searching() == 0 })
	close(h.gates["create"])
	testutil.WaitFor(t, "the seat back", func() bool { return len(h.given()) == 1 })
	got := a.Collect(100 * time.Millisecond)
	if n := handoffs(got); n != 0 {
		t.Errorf("%d 20600s after the cancel", n)
	}
	if n := len(messagesOf(got, jamgroups.Queue, 44202)); n != 0 {
		t.Errorf("%d 44202s after the cancel", n)
	}
	if got := f.mm.Searching(); got != 0 {
		t.Errorf("%d parties search", got)
	}
}

// A player whose lobby connection closes in either gap of the pop is not sent, and its seat goes back.
func TestADisconnectDuringAPopGivesTheSeatBack(t *testing.T) {
	t.Parallel()
	for _, call := range []string{"create", "elsewhere"} {
		t.Run(call, func(t *testing.T) {
			t.Parallel()
			f := newFixture(t, matchmaker.Settings{MinimumPlayers: 1})
			a := f.login("Alpha")
			h := hold(f, call)
			a.enterQueue()
			h.reached(t, call)
			a.Close()
			testutil.WaitFor(t, "the session's end", func() bool { return f.h.Server.SessionOf(a.account.ID) == nil })
			close(h.gates[call])
			testutil.WaitFor(t, "the seat back", func() bool { return len(h.given()) == 1 })
			if got := f.mm.InGameFound(); got != 0 {
				t.Errorf("%d players in Game Found!", got)
			}
		})
	}
}

// A party that cancels and searches again while its first match is being made gets one match, of the second search, and the seat of the
// first goes back.
func TestASearchAgainWhileTheMatchIsMadeGoesToOneMatch(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 1})
	a := f.login("Alpha")
	h := hold(f, "create")
	a.enterQueue()
	h.reached(t, "create")
	a.cancelQueue()
	a.enterQueue()
	testutil.WaitFor(t, "the second search", func() bool { return f.mm.Searching() == 1 })
	close(h.gates["create"])
	got := a.Expect(jamgroups.Handoff, 20600)
	testutil.WaitFor(t, "the seat back", func() bool { return len(h.given()) == 1 })
	h.mu.Lock()
	first, last := h.made[0].Conn, h.made[len(h.made)-1].Conn
	h.mu.Unlock()
	if back := h.given()[0]; back != first {
		t.Errorf("the seat back is connection %d, not the first search's %d", back, first)
	}
	if conn := jamcodec.UintAt(jamcodec.MessageAt(got.Value, "+0x80"), "+0x28"); conn != last || conn == first {
		t.Errorf("the 20600 is of connection %d: the first search's is %d, the second's %d", conn, first, last)
	}
	if n := handoffs(a.Collect(100 * time.Millisecond)); n != 0 {
		t.Errorf("%d more 20600s", n)
	}
}

// A failed match gives its tickets back, but not the one cancelled in the gap, and tells only who stays.
func TestAFailureAfterACancelKeepsOnlyWhoStayed(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 2})
	a, b := f.login("Alpha"), f.login("Bravo")
	h := hold(f, "create")
	h.fail = errors.New("the test's failure")
	a.enterQueue()
	a.Expect(jamgroups.Queue, 44201)
	b.enterQueue()
	h.reached(t, "create")
	a.cancelQueue()
	close(h.gates["create"])
	if text := jamcodec.StringAt(b.Expect(jamgroups.ChatIn, 20400).Value, "+0x100"); !strings.Contains(text, "queue") {
		t.Errorf("the player who stays reads %q", text)
	}
	if n := len(messagesOf(a.Collect(100*time.Millisecond), jamgroups.ChatIn, 20400)); n != 0 {
		t.Error("the player who cancelled was told")
	}
	if got := f.mm.TicketsOf()[unknownCard]; got != 1 {
		t.Errorf("%d players search", got)
	}
}

// One pop runs per card: what comes while it waits looks again when it has done, so a party that searches meanwhile joins the match being
// made instead of making a second one, and a Retry returns at once.
func TestOnePopRunsPerCard(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 1})
	a, b := f.login("Alpha"), f.login("Bravo")
	h := hold(f, "create")
	a.enterQueue()
	h.reached(t, "create")
	b.enterQueue()
	testutil.WaitFor(t, "the second party", func() bool { return f.mm.Searching() == 2 })
	f.h.Server.LockState()
	f.mm.Retry(0)
	f.h.Server.UnlockState()
	close(h.gates["create"])
	a.Expect(jamgroups.Handoff, 20600)
	b.Expect(jamgroups.Handoff, 20600)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.most != 1 {
		t.Errorf("%d calls of CreateMatch at once", h.most)
	}
	if h.made[0].Match != h.made[1].Match {
		t.Errorf("two matches: %v and %v", h.made[0].Match, h.made[1].Match)
	}
}

// A pop's call that ends with the server's shutdown leaves no timer asking again.
func TestAShutdownEndsTheRetries(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 1, Context: ctx})
	a := f.login("Alpha")
	h := hold(f, "create")
	h.fail = atCapacity
	a.enterQueue()
	h.reached(t, "create")
	cancel()
	close(h.gates["create"])
	a.Expect(jamgroups.ChatIn, 20400)
	time.Sleep(2500 * time.Millisecond) // past fullRetry
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.creating != 0 {
		t.Errorf("%d calls still out", h.creating)
	}
	select {
	case <-h.came:
		t.Error("asked again after the shutdown")
	default:
	}
}

// A panic in a pop's call ends only that pop: the ticket stays in the queue and the card's next pop places it.
func TestAPanicInAPopKeepsTheQueue(t *testing.T) {
	t.Parallel()
	f := newFixture(t, matchmaker.Settings{MinimumPlayers: 1})
	a := f.login("Alpha")
	h := hold(f)
	h.panics = true
	a.enterQueue()
	f.waitLines("the test's panic", 1)
	if got := f.mm.Searching(); got != 1 {
		t.Fatalf("%d parties search after the panic", got)
	}
	f.h.Server.LockState()
	f.mm.Retry(unknownCard)
	f.h.Server.UnlockState()
	a.Expect(jamgroups.Handoff, 20600)
}
