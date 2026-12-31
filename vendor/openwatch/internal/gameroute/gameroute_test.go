// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gameroute

import (
	"bytes"
	"context"
	"net"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/logx"
)

// fast sets the pick's timings short for a test, and puts them back after it.
func fast(t *testing.T) {
	t.Helper()
	r, fr, fi, sp, wa, ml := Rounds, FinalRounds, Finalists, Spacing, Wait, MaxLoss
	ri, re, rm := RepickIdle, RepickEvery, RepickMargin
	me, mi, mw, fl, fm, fh, cl, cw, cc, cs := MonitorEvery, MonitorIdleEvery, MonitorWindow, FailoverLost, FailoverMargin, FailoverHold,
		CopyLost, CopyWindow, CopyClean, CopySkew
	t.Cleanup(func() {
		Rounds, FinalRounds, Finalists, Spacing, Wait, MaxLoss = r, fr, fi, sp, wa, ml
		RepickIdle, RepickEvery, RepickMargin = ri, re, rm
		MonitorEvery, MonitorIdleEvery, MonitorWindow, FailoverLost, FailoverMargin, FailoverHold, CopyLost, CopyWindow, CopyClean, CopySkew =
			me, mi, mw, fl, fm, fh, cl, cw, cc, cs
	})
	Rounds, FinalRounds, Finalists, Spacing, Wait = 12, 20, 3, 4*time.Millisecond, 250*time.Millisecond
	MonitorEvery, MonitorIdleEvery = time.Hour, time.Hour // a test that watches the routes sets its own
}

// fakeServer answers probes on loopback by a rule over the order its source ports were first heard in (k) and how many
// probes that port sent before (n): after delay, or never when drop. It notes the ports the other datagrams came from.
type fakeServer struct {
	c     *net.UDPConn
	mu    sync.Mutex
	order map[int]int
	ports []int
	sent  map[int]int
	game  []int
	drop  func(port int) bool // the ports whose route died: nothing from them is answered or noted
}

func newFake(t *testing.T, rule func(k, n int) (delay time.Duration, drop bool)) *fakeServer {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	f := &fakeServer{c: c, order: map[int]int{}, sent: map[int]int{}}
	go func() {
		buf := make([]byte, 2048)
		for {
			n, from, err := c.ReadFromUDP(buf)
			if err != nil {
				if strings.Contains(err.Error(), "closed") {
					return
				}
				continue
			}
			f.mu.Lock()
			if f.drop != nil && f.drop(from.Port) {
				f.mu.Unlock()
				continue
			}
			if !IsProbe(buf[:n]) {
				f.game = append(f.game, from.Port)
				f.mu.Unlock()
				continue
			}
			k, ok := f.order[from.Port]
			if !ok {
				k = len(f.ports)
				f.order[from.Port] = k
				f.ports = append(f.ports, from.Port)
			}
			count := f.sent[from.Port]
			f.sent[from.Port]++
			f.mu.Unlock()
			delay, drop := rule(k, count)
			if drop {
				continue
			}
			b := append([]byte(nil), buf[:n]...)
			Answer(b)
			time.AfterFunc(delay, func() { _, _ = c.WriteToUDP(b, from) })
		}
	}()
	return f
}

func (f *fakeServer) addr() netip.AddrPort { return f.c.LocalAddr().(*net.UDPAddr).AddrPort() }

func (f *fakeServer) port(k int) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if k >= len(f.ports) {
		return -1
	}
	return f.ports[k]
}

func (f *fakeServer) heardPorts() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.ports)
}

func (f *fakeServer) gamePorts() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.game...)
}

// choose picks keep of n sockets to f; the first is the best.
func choose(t *testing.T, f *fakeServer, n, keep int) ([]Conn, []Times) {
	t.Helper()
	cs, times, err := Choose(context.Background(), f.addr(), n, keep)
	if err != nil {
		t.Fatalf("Choose: %v", err)
	}
	t.Cleanup(func() {
		for _, c := range cs {
			c.Close()
		}
	})
	return cs, times
}

func portOf(c Conn) int { return LocalPort(c) }

// Choose keeps the socket the server answers fastest, and every socket was timed.
// Catches: a pick that keeps the first or last socket, or one whose answers did not come back.
func TestChooseKeepsTheSocketWithTheFastestAnswers(t *testing.T) {
	fast(t)
	f := newFake(t, func(k, _ int) (time.Duration, bool) {
		if k == 3 {
			return 0, false
		}
		return 40 * time.Millisecond, false
	})
	cs, times := choose(t, f, 6, 1)
	if len(cs) != 1 || portOf(cs[0]) != f.port(3) {
		t.Fatalf("kept %d sockets, the first port %d; want one, the fast %d (times %v)", len(cs), portOf(cs[0]), f.port(3), times)
	}
	for _, tm := range times {
		if len(tm.Answers) == 0 {
			t.Fatalf("a socket got no answers: %v", times)
		}
	}
	if len(times) != 6 || times[0].Median() >= 20*time.Millisecond {
		t.Fatalf("times %v: want all 6, the kept fast route's first (its median is what the server's log shows)", times)
	}
}

// A route whose round trip jumps loses to a steady one, even with the lower median.
// Catches: a pick by the median alone, which keeps a route that stutters in a match.
func TestChoosePrefersASteadyRouteToAJitteryOne(t *testing.T) {
	fast(t)
	f := newFake(t, func(k, n int) (time.Duration, bool) {
		switch {
		case k == 0 && n%4 == 3:
			return 120 * time.Millisecond, false // the jittery route: 10 ms, but every fourth 120
		case k == 0:
			return 10 * time.Millisecond, false
		case k == 1:
			return 30 * time.Millisecond, false // the steady one
		}
		return 150 * time.Millisecond, false
	})
	cs, times := choose(t, f, 3, 1)
	if c := cs[0]; portOf(c) != f.port(1) {
		t.Fatalf("kept port %d, want the steady %d (jittery %d; times %v)", portOf(c), f.port(1), f.port(0), times)
	}
}

// A route that loses probes loses to a slower one that loses none.
// Catches: a pick that ranks the answers it got and forgets the ones that never came.
func TestChooseLeavesALossyRoute(t *testing.T) {
	fast(t)
	f := newFake(t, func(k, n int) (time.Duration, bool) {
		switch k {
		case 0:
			return 0, n%3 == 0 // a third lost
		case 1:
			return 20 * time.Millisecond, false
		}
		return 150 * time.Millisecond, false
	})
	cs, times := choose(t, f, 3, 1)
	if c := cs[0]; portOf(c) != f.port(1) {
		t.Fatalf("kept port %d, want the lossless %d (lossy %d; times %v)", portOf(c), f.port(1), f.port(0), times)
	}
}

// A server that answers nothing gives ErrNoAnswer and no socket.
// Catches: a launcher that bridges to a server that does not know the probes.
func TestChooseWithoutAnswersGivesNoSocket(t *testing.T) {
	fast(t)
	f := newFake(t, func(int, int) (time.Duration, bool) { return 0, true })
	c, _, err := Choose(context.Background(), f.addr(), 3, 1)
	if err != ErrNoAnswer || c != nil {
		t.Fatalf("Choose: %v, %v; want ErrNoAnswer and no socket", c, err)
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// bridgeTo starts a bridge from a fresh loopback socket to server over upstream, and a game socket that sends to it.
func bridgeTo(t *testing.T, server netip.AddrPort, routes []Conn, n int) (game *net.UDPConn, log *syncBuffer) {
	t.Helper()
	local, err := Listen(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), 0))
	if err != nil {
		t.Fatal(err)
	}
	log = &syncBuffer{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { Bridge(ctx, local, routes, server, n, logx.New(log)); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	game, err = net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: LocalPort(local)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { game.Close() })
	return game, log
}

// Bridge passes the game's datagrams to the server and the server's back to the game, and keeps probe answers from it.
// Catches: a bridge that answers the wrong source, or hands the game a probe it cannot read.
func TestBridgeCarriesBothWaysAndKeepsProbesFromTheGame(t *testing.T) {
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	upstream, err := net.DialUDP("udp4", nil, server.LocalAddr().(*net.UDPAddr))
	if err != nil {
		t.Fatal(err)
	}
	game, _ := bridgeTo(t, server.LocalAddr().(*net.UDPAddr).AddrPort(), []Conn{upstream}, 0)
	if _, err := game.Write([]byte("from the game")); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 64)
	_ = server.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, from, err := server.ReadFromUDP(buf)
	if err != nil || string(buf[:n]) != "from the game" {
		t.Fatalf("server read %q, %v", buf[:n], err)
	}
	if from.Port != portOf(upstream) {
		t.Fatalf("server heard port %d, want the chosen socket's %d", from.Port, portOf(upstream))
	}
	_, _ = server.WriteToUDP(probe(1, 1), from)
	answer := probe(1, 1)
	Answer(answer)
	_, _ = server.WriteToUDP(answer, from)
	_, _ = server.WriteToUDP([]byte("from the server"), from)
	_ = game.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err = game.Read(buf)
	if err != nil || string(buf[:n]) != "from the server" {
		t.Fatalf("game read %q, %v; want the server's datagram and no probe", buf[:n], err)
	}
}

// Between matches the bridge moves to a clearly better route, and the next match's datagrams take it.
// Catches: a bridge that keeps the route it began with after that route slowed down.
func TestBridgeMovesToABetterRouteBetweenMatches(t *testing.T) {
	fast(t)
	MonitorEvery, RepickIdle, RepickEvery, RepickMargin = 10*time.Millisecond, 60*time.Millisecond, 0, 2*time.Millisecond
	f := newFake(t, func(k, _ int) (time.Duration, bool) {
		if k == 0 {
			return 40 * time.Millisecond, false // the route the game began on
		}
		return 0, false
	})
	routes, _ := choose(t, f, 1, 1)
	first := portOf(routes[0])
	game, log := bridgeTo(t, f.addr(), routes, 3)
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(log.String(), "moved to a better route") {
		if time.Now().After(deadline) {
			t.Fatalf("no move in 10 s; log %q", log.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := game.Write([]byte("next match")); err != nil {
		t.Fatal(err)
	}
	for time.Now().Before(deadline) && len(f.gamePorts()) == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	if got := f.gamePorts(); len(got) != 1 || got[0] == first {
		t.Fatalf("the next match came from ports %v, want one of the new routes (not %d)", got, first)
	}
}

// A match that begins while the bridge times new routes keeps the route it began on.
// Catches: a move under a match, whose server knows the game by the address it came from.
func TestBridgeNeverMovesAMatchThatBeganWhileItMeasured(t *testing.T) {
	fast(t)
	Rounds, FinalRounds, Spacing = 40, 40, 10*time.Millisecond // a re-pick of 0.8 s, so the match begins inside it
	MonitorEvery, RepickIdle, RepickEvery = 10*time.Millisecond, 60*time.Millisecond, 0
	f := newFake(t, func(k, _ int) (time.Duration, bool) {
		if k == 0 {
			return 40 * time.Millisecond, false
		}
		return 0, false
	})
	routes, _ := choose(t, f, 1, 1)
	first := portOf(routes[0])
	game, log := bridgeTo(t, f.addr(), routes, 3)
	deadline := time.Now().Add(10 * time.Second)
	for f.heardPorts() < 2 { // the re-pick's sockets are being timed
		if time.Now().After(deadline) {
			t.Fatal("no re-pick began in 10 s")
		}
		time.Sleep(2 * time.Millisecond)
	}
	for range 150 { // the match: a datagram every 10 ms, past the re-pick's end
		if _, err := game.Write([]byte("in a match")); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if strings.Contains(log.String(), "moved") {
		t.Fatalf("the bridge moved during a match; log %q", log.String())
	}
	for _, p := range f.gamePorts() {
		if p != first {
			t.Fatalf("a datagram of the match came from port %d, want all from %d", p, first)
		}
	}
}

// watchRoutes sets the monitor fast for a test of the moves and the copies.
func watchRoutes() {
	MonitorEvery, MonitorIdleEvery, MonitorWindow, Wait = 10*time.Millisecond, 10*time.Millisecond, 15, 100*time.Millisecond
	FailoverLost, FailoverMargin, FailoverHold = 3, 25*time.Millisecond, 0
	CopyLost, CopyWindow, CopyClean, CopySkew = 2, 50, time.Hour, 10*time.Millisecond
	RepickIdle = time.Hour
}

// sendFor has the game send a numbered datagram every 5 ms for d.
func sendFor(t *testing.T, game *net.UDPConn, d time.Duration, from int) int {
	t.Helper()
	i := from
	for end := time.Now().Add(d); time.Now().Before(end); i++ {
		if _, err := game.Write([]byte{'g', byte(i >> 8), byte(i)}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	return i
}

// In a match, the game's route dies: the bridge moves the game to a healthy spare at once, and its datagrams go on.
// Catches: a bridge that keeps the game on a dead route until the match ends, or moves it to a spare that is no better.
func TestBridgeMovesAMatchOffADeadRoute(t *testing.T) {
	fast(t)
	watchRoutes()
	var dead sync.Map // ports whose route died: probes and the game's datagrams lost
	f := newFake(t, func(k, _ int) (time.Duration, bool) {
		if k == 0 {
			return 0, false
		}
		return 10 * time.Millisecond, false
	})
	routes, _ := choose(t, f, 3, 3)
	first := portOf(routes[0])
	if first != f.port(0) {
		t.Fatalf("the game's route is port %d, want the fastest %d", first, f.port(0))
	}
	game, log := bridgeTo(t, f.addr(), routes, 0)
	n := sendFor(t, game, 300*time.Millisecond, 0) // the match, on a healthy route
	if strings.Contains(log.String(), "moved") || strings.Contains(log.String(), "also goes") {
		t.Fatalf("moved off a healthy route, or copied its datagrams; log %q", log.String())
	}
	dead.Store(first, true)
	f.mu.Lock()
	f.drop = func(port int) bool { _, ok := dead.Load(port); return ok }
	f.mu.Unlock()
	before := len(f.gamePorts())
	sendFor(t, game, time.Second, n)
	if !strings.Contains(log.String(), "moved to a spare") {
		t.Fatalf("no move off the dead route; log %q", log.String())
	}
	ports := f.gamePorts()[before:]
	if len(ports) == 0 || ports[len(ports)-1] == first {
		t.Fatalf("after the move the game's datagrams still go on the dead route (ports %v)", ports)
	}
}

// In a match, the game's route loses one probe in ten: too little to leave it, enough that each datagram also goes on a
// spare, so the server gets one copy when the route loses the other.
// Catches: a bridge that leaves a route for a little loss (and moves back and forth), or never covers the loss.
func TestBridgeCopiesTheGameOnASpareWhileItsRouteLoses(t *testing.T) {
	fast(t)
	watchRoutes()
	var losing atomic.Bool // from after the join
	f := newFake(t, func(k, n int) (time.Duration, bool) {
		if k == 0 {
			return 0, losing.Load() && n%10 == 9
		}
		return 5 * time.Millisecond, false // within CopySkew of the route
	})
	routes, _ := choose(t, f, 3, 3)
	first := portOf(routes[0])
	if first != f.port(0) {
		t.Fatalf("the game's route is port %d, want the fastest %d", first, f.port(0))
	}
	game, log := bridgeTo(t, f.addr(), routes, 0)
	losing.Store(true)
	sendFor(t, game, 1500*time.Millisecond, 0)
	if !strings.Contains(log.String(), "also goes on a spare") {
		t.Fatalf("no copies while the route lost; log %q", log.String())
	}
	if strings.Contains(log.String(), "moved") {
		t.Fatalf("moved off a route that lost one in ten; log %q", log.String())
	}
	seen := map[int]bool{}
	for _, p := range f.gamePorts() {
		seen[p] = true
	}
	if !seen[first] || len(seen) != 2 {
		t.Fatalf("the game's datagrams came from ports %v, want the route's %d and one spare", seen, first)
	}
}

// A route that loses, with spares all much slower: no copies, which would come after the next datagram and be dropped.
// Catches: copies on a spare too far behind to make up for anything, doubling the traffic for nothing.
func TestBridgeSendsNoCopiesOnASpareTooFarBehind(t *testing.T) {
	fast(t)
	watchRoutes()
	var losing atomic.Bool
	f := newFake(t, func(k, n int) (time.Duration, bool) {
		if k == 0 {
			return 0, losing.Load() && n%10 == 9
		}
		return 40 * time.Millisecond, false
	})
	routes, _ := choose(t, f, 3, 3)
	game, log := bridgeTo(t, f.addr(), routes, 0)
	losing.Store(true)
	sendFor(t, game, 1500*time.Millisecond, 0)
	if strings.Contains(log.String(), "also goes on a spare") {
		t.Fatalf("copies on a spare 40 ms behind; log %q", log.String())
	}
	seen := map[int]bool{}
	for _, p := range f.gamePorts() {
		seen[p] = true
	}
	if len(seen) != 1 {
		t.Fatalf("the game's datagrams came from ports %v, want the route's alone", seen)
	}
}

// Copies stay on their spare while it qualifies, though another spare of the same level measures a little closer now:
// each change of the copies' address costs the server a new one to follow.
// Catches: copies that hop between spares of one level as their medians jitter (seen on a loaded CI machine).
func TestCopiesStayOnTheirSpareWhileItQualifies(t *testing.T) {
	fast(t)
	at := func(ms float64) *route {
		r := &route{}
		for range MonitorWindow {
			r.samples = append(r.samples, sample{rtt: time.Duration(ms * float64(time.Millisecond))})
		}
		return r
	}
	cur, a, b2, far := at(1), at(5.2), at(5), at(1+float64(CopySkew/time.Millisecond)+5)
	br := &bridge{routes: []*route{cur, a, b2, far}}
	if got := br.closest(time.Millisecond, nil); got != b2 {
		t.Fatal("with no copies yet, the closest spare is not the one taken")
	}
	if got := br.closest(time.Millisecond, a); got != a {
		t.Fatal("the copies left a spare that still qualifies for one 0.2 ms closer")
	}
	if got := br.closest(time.Millisecond, far); got != b2 {
		t.Fatal("the copies stayed on a spare past CopySkew")
	}
}
