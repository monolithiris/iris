// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/game/link"
	"openwatch/internal/gamehost"
	"openwatch/internal/logx"
)

// countingMatch counts its ticks, the tick it last ran and how long it stalls on each.
type countingMatch struct {
	Match
	id    gamehost.MatchID
	ticks atomic.Int64
	last  atomic.Int64
	stall atomic.Int64 // nanoseconds
}

func (m *countingMatch) ID() gamehost.MatchID { return m.id }
func (m *countingMatch) Card() uint64         { return 0 }
func (m *countingMatch) Ended() bool          { return false }
func (m *countingMatch) Players() []Player    { return nil }
func (m *countingMatch) Label() string        { return "a match" }
func (m *countingMatch) MapName() string      { return "a map" }
func (m *countingMatch) Update(_ float64, tick, _ int) {
	m.ticks.Add(1)
	m.last.Store(int64(tick))
	if d := m.stall.Load(); d > 0 {
		time.Sleep(time.Duration(d))
	}
}

// runMatch runs a match on a runner of its own, with a route for the connection.
func runMatch(s *Server, m Match, conn uint64) *runner {
	r := s.newRunner()
	r.match = m
	if c, ok := m.(*countingMatch); ok {
		r.id = c.id
	}
	s.mu.Lock()
	s.routes[conn] = &route{runner: r}
	s.mu.Unlock()
	r.start()
	return r
}

// datagramOf is a link datagram of the connection that opens with no key.
func datagramOf(conn uint32) []byte {
	d := make([]byte, link.HeaderSize)
	d[link.HeaderSize-1] = link.Magic
	binary.LittleEndian.PutUint32(d[link.TagSize:], conn<<4)
	return d
}

func started(t *testing.T) *Server {
	t.Helper()
	s := New(Config{Log: logx.New(io.Discard)})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	return s
}

// One match that stalls makes no other match late: the other keeps its ticks, and both keep the numbers the clock gives every match.
func TestAStalledMatchMakesNoOtherLate(t *testing.T) {
	s := started(t)
	stalled, other := &countingMatch{id: gamehost.MatchID{1}}, &countingMatch{id: gamehost.MatchID{2}}
	stalled.stall.Store(int64(300 * time.Millisecond))
	runMatch(s, stalled, 1)
	runMatch(s, other, 2)
	began := time.Now()
	time.Sleep(time.Second)
	had := other.ticks.Load()
	want := int64(time.Since(began) / tickInterval)
	if had < want*8/10 {
		t.Fatalf("the other match ran %d ticks of about %d while one stalled", had, want)
	}
	if ran := stalled.ticks.Load(); ran > 8 {
		t.Fatalf("the stalled match ran %d ticks of 300 ms in a second", ran)
	}
	if a, b := stalled.last.Load(), other.last.Load(); b-a > want || a > b+1 {
		t.Fatalf("tick numbers %d and %d: a stalled match's skipped ticks keep it on the clock", a, b)
	}
}

// A match that is behind loses its own datagrams. The reader does not wait for it, so the datagrams of another match still arrive.
func TestAFullInboxHoldsUpNoOtherMatch(t *testing.T) {
	s := started(t)
	stalled, other := &countingMatch{id: gamehost.MatchID{1}}, &countingMatch{id: gamehost.MatchID{2}}
	stalled.stall.Store(int64(2 * time.Second))
	runMatch(s, stalled, 1)
	runMatch(s, other, 2)
	time.Sleep(50 * time.Millisecond) // the stalled match is in its tick now
	for range inboxSize + 50 {
		s.route(datagram{datagramOf(1), &net.UDPAddr{}, time.Now()})
	}
	if got := s.drops.count[dropInboxFull].Load(); got < 50 {
		t.Fatalf("%d dropped of a full inbox", got)
	}
	before := s.drops.count[dropUnknown].Load()
	s.route(datagram{datagramOf(2), &net.UDPAddr{}, time.Now()})
	deadline := time.Now().Add(time.Second)
	for s.drops.count[dropUnknown].Load() == before { // no link of the match has it: its handling counts it
		if time.Now().After(deadline) {
			t.Fatal("the other match's datagram did not arrive")
		}
		time.Sleep(time.Millisecond)
	}
	stalled.stall.Store(0)
}

// A lobby call for a match that stalls ends with its context, and a call for another match does not wait for it.
func TestACallWaitsOnlyForItsMatch(t *testing.T) {
	s := started(t)
	stalled, other := &countingMatch{id: gamehost.MatchID{1}}, &countingMatch{id: gamehost.MatchID{2}}
	stalled.stall.Store(int64(2 * time.Second))
	runMatch(s, stalled, 1)
	runMatch(s, other, 2)
	time.Sleep(50 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := s.Lineup(ctx, gamehost.MatchID{1}); err == nil {
		t.Fatal("a call for the stalled match came back inside its tick")
	}
	began := time.Now()
	if _, err := s.Lineup(context.Background(), gamehost.MatchID{2}); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > 200*time.Millisecond {
		t.Fatalf("the call for the other match took %v", took)
	}
	stalled.stall.Store(0)
}

// A lobby that reads no events holds up no match.
func TestALobbyThatDoesNotReadHoldsUpNoMatch(t *testing.T) {
	s := started(t)
	m := &countingMatch{id: gamehost.MatchID{1}}
	r := runMatch(s, m, 1)
	for range eventBuffer + 100 {
		if !r.do(func() { s.emit(gamehost.Joined{}) }) {
			t.Fatal("the runner ended")
		}
	}
	had := m.ticks.Load()
	time.Sleep(200 * time.Millisecond)
	if m.ticks.Load() <= had {
		t.Fatal("no tick ran with the lobby's events unread")
	}
}

// A panicking call reaches its caller as a failed call and its runner goes on.
func TestAPanickingCallFailsAlone(t *testing.T) {
	s := started(t)
	m := &countingMatch{id: gamehost.MatchID{1}}
	r := runMatch(s, m, 1)
	_, err := call(context.Background(), s, func() struct{} {
		r.do(func() { panic("no") })
		return struct{}{}
	})
	if err == nil {
		t.Fatal("no error")
	}
	had := m.ticks.Load()
	time.Sleep(100 * time.Millisecond)
	if m.ticks.Load() <= had {
		t.Fatal("the runner stopped")
	}
}

// A runner with nothing left ends, and a call then does not run.
func TestACallOfAnEndedRunner(t *testing.T) {
	s := started(t)
	r := s.newRunner()
	r.start()
	deadline := time.Now().Add(10 * time.Second)
	for len(s.listedRunners()) > 0 {
		if time.Now().After(deadline) {
			t.Fatal("the runner did not end")
		}
		time.Sleep(time.Millisecond)
	}
	if r.do(func() {}) {
		t.Fatal("a runner that ended ran a call")
	}
}

// panickyMatch's every update panics, and it says when it was told to send a player home.
type panickyMatch struct {
	countingMatch
	updates atomic.Int64
}

func (m *panickyMatch) Update(float64, int, int) {
	m.updates.Add(1)
	panic("no")
}

// A match whose every tick panics is given up, and it does not update again. Another match runs on through all of it.
func TestABrokenMatchIsGivenUp(t *testing.T) {
	s := NewDetached(Config{Log: logx.New(io.Discard), SendEvery: 1}, discardConn{})
	broken := &panickyMatch{}
	other := &countingMatch{id: gamehost.MatchID{2}}
	runMatch(s, broken, 1)
	runMatch(s, other, 2)
	for range brokenAfter + 50 {
		s.TickAt(0)
	}
	if got := broken.updates.Load(); got != brokenAfter {
		t.Fatalf("%d updates of a match given up after %d", got, brokenAfter)
	}
	if got := other.ticks.Load(); got != brokenAfter+50 {
		t.Fatalf("the other match ran %d ticks", got)
	}
	if got := len(s.listedRunners()); got != 1 {
		t.Fatalf("%d runners left: the broken match has no link left to wait for", got)
	}
}

// A match that is slow to make holds up no other: it is made off to the side.
func TestMakingAMatchHoldsUpNoOther(t *testing.T) {
	making := make(chan struct{})
	s := New(Config{Log: logx.New(io.Discard), NewMatch: func(gamehost.MapSpec, uint64, func(Player)) (Match, error) {
		<-making
		return &countingMatch{id: gamehost.MatchID{9}}, nil
	}})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	other := &countingMatch{id: gamehost.MatchID{2}}
	runMatch(s, other, 2)
	done := make(chan error, 1)
	go func() {
		_, err := s.CreateMatch(context.Background(), gamehost.MapSpec{}, nil, 0)
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	had := other.ticks.Load()
	time.Sleep(200 * time.Millisecond)
	if got := other.ticks.Load() - had; got < 5 {
		t.Fatalf("the other match ran %d ticks while one was made", got)
	}
	began := time.Now()
	if _, err := s.Lineup(context.Background(), gamehost.MatchID{2}); err != nil || time.Since(began) > 200*time.Millisecond {
		t.Fatalf("a call took %v while a match was made: %v", time.Since(began), err)
	}
	close(making)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A datagram source is the same as the game's address by IP, port and zone, whether its IPv4 address has four bytes or sixteen,
// and the comparison allocates nothing.
// Catches: a moved-address check that takes one address for two (or two for one), or builds strings per datagram.
func TestSameAddr(t *testing.T) {
	four := &net.UDPAddr{IP: net.IP{192, 0, 2, 7}, Port: 4000}
	mapped := &net.UDPAddr{IP: net.IPv4(192, 0, 2, 7), Port: 4000}
	v6 := &net.UDPAddr{IP: net.ParseIP("fe80::1"), Port: 4000, Zone: "eth0"}
	for _, c := range []struct {
		a, b *net.UDPAddr
		want bool
	}{
		{four, mapped, true},
		{mapped, four, true},
		{four, &net.UDPAddr{IP: net.IP{192, 0, 2, 7}, Port: 4001}, false},
		{four, &net.UDPAddr{IP: net.IP{192, 0, 2, 8}, Port: 4000}, false},
		{v6, &net.UDPAddr{IP: net.ParseIP("fe80::1"), Port: 4000, Zone: "eth1"}, false},
		{v6, v6, true},
		{nil, nil, true},
		{nil, four, false},
	} {
		if got := sameAddr(c.a, c.b); got != c.want {
			t.Errorf("sameAddr(%v, %v) = %v", c.a, c.b, got)
		}
	}
	if n := testing.AllocsPerRun(100, func() { sameAddr(four, mapped) }); n != 0 {
		t.Fatalf("%v allocations", n)
	}
}

// A tick that does not end is said in the log.
func TestAStuckTickIsLogged(t *testing.T) {
	s := New(Config{Log: logx.New(io.Discard)})
	r := s.newRunner()
	r.workBegan.Store(time.Now().Add(-time.Minute).UnixNano())
	s.runners = append(s.runners, r)
	s.checkStuck(time.Now())
	if !r.saidStuck.Load() {
		t.Fatal("not said")
	}
	if text := stacks(); !strings.Contains(text, "TestAStuckTickIsLogged") || strings.Contains(text, "(0x") {
		t.Fatalf("stacks %.400s", text)
	}
}

// A runner stuck in a tick costs a lobby call no wait, a call already waiting gives up when the tick has run for stuckAfter, and the
// function given does not run. Catches: every lobby call holding the lobby's state lock for its whole timeout behind one stuck match.
func TestAStuckRunnerAnswersCallsWithoutWaiting(t *testing.T) {
	s := New(Config{Log: logx.New(io.Discard)})
	r := s.newRunner()
	r.workBegan.Store(time.Now().Add(-time.Minute).UnixNano())
	began := time.Now()
	if r.do(func() { t.Error("ran on a stuck runner") }) {
		t.Fatal("do says it ran")
	}
	if took := time.Since(began); took > 100*time.Millisecond {
		t.Fatalf("took %v", took)
	}
	r.workBegan.Store(time.Now().Add(-stuckAfter + 200*time.Millisecond).UnixNano())
	began = time.Now()
	if r.do(func() { t.Error("ran on a stuck runner") }) {
		t.Fatal("do says it ran")
	}
	if took := time.Since(began); took > 3*time.Second {
		t.Fatalf("a waiting call took %v", took)
	}
}

// A call that does not end counts as stuck like a tick, and the runner answers again once it has ended.
func TestALongCallCountsAsStuckUntilItEnds(t *testing.T) {
	s := started(t)
	r := runMatch(s, &countingMatch{id: gamehost.MatchID{1}}, 1)
	release, inside := make(chan struct{}), make(chan struct{})
	go r.do(func() {
		close(inside)
		<-release
	})
	<-inside
	if r.workBegan.Load() == 0 {
		t.Fatal("a running call is not marked")
	}
	r.workBegan.Store(time.Now().Add(-time.Minute).UnixNano())
	if r.do(func() {}) {
		t.Fatal("ran behind a stuck call")
	}
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for !r.do(func() {}) {
		if time.Now().After(deadline) {
			t.Fatal("the runner does not answer after the call ended")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// blockedMatch's tick does not end before release.
type blockedMatch struct {
	countingMatch
	release chan struct{}
}

func (m *blockedMatch) Update(float64, int, int) {
	m.ticks.Add(1)
	<-m.release
}

// A lobby call about a stuck match fails, at once, and does not answer as if the match had ended, while a list of matches goes on past it.
// Catches: the lobby taking a stuck match's players for players in no match, and seating them in another.
func TestACallAboutAStuckMatchFailsInsteadOfFindingNone(t *testing.T) {
	s := started(t)
	m := &blockedMatch{release: make(chan struct{})}
	m.id = gamehost.MatchID{1}
	defer close(m.release)
	r := s.newRunner()
	r.match, r.id = m, m.id
	r.start()
	for deadline := time.Now().Add(5 * time.Second); m.ticks.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no tick ran")
		}
	}
	r.workBegan.Store(time.Now().Add(-time.Minute).UnixNano())
	began := time.Now()
	if _, err := s.Lineup(context.Background(), m.id); !errors.Is(err, gamehost.ErrUnavailable) {
		t.Fatalf("the call answered %v", err)
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("the call took %v", took)
	}
	if _, err := s.Snapshot(context.Background()); err != nil {
		t.Fatalf("a list of matches failed: %v", err)
	}
}

// A match stuck for long is given up: its players are told to have left and are in no match, it is off the lists but still counts against
// the machine's room, and it ends quietly if it ever comes back. Catches: a frozen match's players held in it until the server restarts.
func TestAMatchStuckForLongIsGivenUp(t *testing.T) {
	s := started(t)
	m := &blockedMatch{release: make(chan struct{})}
	m.id = gamehost.MatchID{1}
	r := s.newRunner()
	r.match, r.id, r.reserved = m, m.id, 1
	r.accounts[7] = true
	r.start()
	for deadline := time.Now().Add(5 * time.Second); m.ticks.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no tick ran")
		}
	}
	r.workBegan.Store(time.Now().Add(-abandonAfter + time.Second).UnixNano())
	s.checkStuck(time.Now())
	if r.abandoned.Load() {
		t.Fatal("given up too soon")
	}
	r.workBegan.Store(time.Now().Add(-abandonAfter).UnixNano())
	s.checkStuck(time.Now())
	select {
	case e := <-s.Events():
		left, ok := e.(gamehost.Left)
		if !ok || left.Account != 7 || left.Match != m.id || left.Card != 0 {
			t.Fatalf("the event is %#v", e)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the lobby was not told")
	}
	if p, err := s.PlayerOf(context.Background(), 7); p != nil || err != nil {
		t.Fatalf("the player is in %+v, %v", p, err)
	}
	s.mu.RLock()
	listed, counted := slices.Contains(s.runners, r), slices.Contains(s.abandoned, r)
	s.mu.RUnlock()
	if listed || !counted {
		t.Fatalf("listed %v, counted %v", listed, counted)
	}
	close(m.release)
	select {
	case <-r.done:
	case <-time.After(5 * time.Second):
		t.Fatal("it did not end when its tick did")
	}
	s.mu.RLock()
	counted = slices.Contains(s.abandoned, r)
	s.mu.RUnlock()
	if counted {
		t.Fatal("still counted after it ended")
	}
}

// A stop does not wait for ever for a match whose tick does not end. Catches: a stuck match keeping the process alive after a stop.
func TestAStopLeavesAStuckMatchBehind(t *testing.T) {
	old := stopGrace
	stopGrace = 100 * time.Millisecond
	t.Cleanup(func() { stopGrace = old })
	s := New(Config{Log: logx.New(io.Discard)})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	m := &blockedMatch{release: make(chan struct{})}
	m.id = gamehost.MatchID{1}
	defer close(m.release)
	runMatch(s, m, 1)
	for deadline := time.Now().Add(5 * time.Second); m.ticks.Load() == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no tick ran")
		}
	}
	stopped := make(chan struct{})
	go func() { s.Stop(); close(stopped) }()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the stop waits for the stuck match")
	}
}

// slowMatch is a match whose ticks run at a rate (TickRater).
type slowMatch struct {
	Match
	rate float64
}

func (m slowMatch) TickRate() float64 { return m.rate }

// A slow motion stretches the time between a match's ticks by its rate (the clients run their command frames at the game
// speed); a match at 1, or one that tells no rate, ticks at the server's interval, and a rate of 0 cannot stop the ticks.
func TestASlowMatchsTicksComeLater(t *testing.T) {
	s := &Server{cfg: Config{TickInterval: 16 * time.Millisecond}}
	tick := float64(16 * time.Millisecond)
	for _, c := range []struct {
		match Match
		want  time.Duration
	}{
		{nil, 16 * time.Millisecond},
		{slowMatch{rate: 1}, 16 * time.Millisecond},
		{slowMatch{rate: 0.375}, time.Duration(tick / 0.375)},
		{slowMatch{rate: 0}, time.Duration(tick / minTickRate)},
	} {
		r := &runner{server: s, match: c.match}
		if got := r.tickInterval(); got != c.want {
			t.Errorf("rate %v: interval %v, want %v", c.match, got, c.want)
		}
	}
}

// A lobby call for a match's lineup, as the lobby made one for every team chat line and voice request: it waits for the
// match's tick that runs to end. An idle match's tick takes nothing; a busy one's, 2 ms here.
func BenchmarkALineupCall(b *testing.B) {
	for _, tick := range []time.Duration{0, 2 * time.Millisecond} {
		b.Run("tick="+tick.String(), func(b *testing.B) {
			s := New(Config{Log: logx.New(io.Discard)})
			if err := s.Start(); err != nil {
				b.Fatal(err)
			}
			defer s.Stop()
			m := &countingMatch{id: gamehost.MatchID{1}}
			m.stall.Store(int64(tick))
			runMatch(s, m, 1)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := s.Lineup(context.Background(), m.id); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// A game whose launcher sends each datagram on two routes stays on its address, and the server sends to both while the
// copies come; a router that gives the game a new port moves it after roamRun datagrams; a dead address hands over
// after roamQuiet.
// Catches: a server that moves on every new datagram from the other route (the address flips many times a second, a
// move logged each time), one that waits roamQuiet on a new port, or one that never sends copies down.
func TestAGameMovesOnARunOrSilenceAndSendsCopiesWhileTheyCome(t *testing.T) {
	a := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 5000}
	b := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 5001}
	at := time.Unix(1000, 0)
	c := &Client{addr: a, addrHeard: at}
	for i := range 50 { // copies: b's is new and first, a's comes second
		at = at.Add(16 * time.Millisecond)
		if c.heardFrom(b, true, 0, at) {
			t.Fatalf("moved to b at copy %d while a was heard", i)
		}
		c.heardFrom(a, false, 0, at.Add(3*time.Millisecond))
	}
	if !sameAddr(c.addr, a) || !sameAddr(c.copyTo(at), b) {
		t.Fatalf("addr %v, copies to %v; want a, and copies to b", c.addr, c.copyTo(at))
	}
	if c.copyTo(at.Add(copyFresh)) != nil {
		t.Fatal("still copies to b copyFresh after it was last heard")
	}

	c = &Client{addr: a, addrHeard: at} // a new port: its datagrams alone, 16 ms apart
	for i := 1; i <= roamRun; i++ {
		moved := c.heardFrom(b, true, 0, at.Add(time.Duration(i)*16*time.Millisecond))
		if moved != (i == roamRun) {
			t.Fatalf("datagram %d of the new port: moved %v, want a move on the %dth", i, moved, roamRun)
		}
	}
	if !sameAddr(c.addr, b) {
		t.Fatalf("addr %v, want b", c.addr)
	}

	c = &Client{addr: a, addrHeard: at} // a went silent: the first datagram after roamQuiet moves
	if !c.heardFrom(b, true, 0, at.Add(roamQuiet)) || !sameAddr(c.addr, b) {
		t.Fatalf("no move after a was silent roamQuiet; addr %v", c.addr)
	}
	c = &Client{addr: a, addrHeard: at}
	if c.heardFrom(b, false, 0, at.Add(time.Hour)) {
		t.Fatal("moved on an old datagram")
	}
}

// A datagram of the game's replayed from another IP, or an old one replayed from its own, never has the match's datagrams
// copied to its address: the server sends a copy of each of its own only to a launcher's second route.
// Catches: an amplifier, where one captured datagram replayed from a victim's address each second has the whole match
// stream (about 1 Mbit/s) sent to the victim.
func TestAReplayedDatagramNeverDrawsCopies(t *testing.T) {
	a := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 5000}
	victim := &net.UDPAddr{IP: net.IPv4(192, 0, 2, 9), Port: 80}
	route2 := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 1), Port: 5001}
	at := time.Unix(1000, 0)
	c := &Client{addr: a, addrHeard: at}
	c.heardFrom(victim, false, 1, at)
	if to := c.copyTo(at); to != nil {
		t.Fatalf("a recent datagram replayed from another IP draws copies to %v", to)
	}
	c.heardFrom(route2, false, copyAge, at)
	if to := c.copyTo(at); to != nil {
		t.Fatalf("an old datagram replayed from the game's IP draws copies to %v", to)
	}
	c.heardFrom(route2, false, 1, at)
	if to := c.copyTo(at); !sameAddr(to, route2) {
		t.Fatalf("a recent copy from the game's IP draws copies to %v, want %v", to, route2)
	}
}
