// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package gameroute

import (
	"context"
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// A simulated network between players and a game server, as the providers' route lottery makes it: each new source
// port lands on one of the paths at random and keeps it, and the server sends every datagram back after its path's
// round trip (the probes, and the simulated game's pings).

type path struct {
	name   string
	rtt    time.Duration
	spike  time.Duration // a spike's round trip, every spikeEvery-th datagram (0: none)
	every  int
	loss   float64
	rank   int // its true quality, 0 best: what a perfect pick keeps
	extras time.Duration
}

var paths = []*path{
	{name: "fast", rtt: 20 * time.Millisecond, rank: 0},
	{name: "medium", rtt: 35 * time.Millisecond, rank: 1},
	{name: "jittery", rtt: 12 * time.Millisecond, spike: 100 * time.Millisecond, every: 4, rank: 2},
	{name: "slow", rtt: 70 * time.Millisecond, rank: 3},
	{name: "lossy", rtt: 10 * time.Millisecond, loss: 0.3, rank: 4},
}

type lottery struct {
	c     *net.UDPConn
	mu    sync.Mutex
	rng   *rand.Rand
	of    map[int]*path // source port: its path
	count map[int]int
}

func newLottery(t *testing.T, seed uint64) *lottery {
	t.Helper()
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	l := &lottery{c: c, rng: rand.New(rand.NewPCG(seed, 1)), of: map[int]*path{}, count: map[int]int{}}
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
			l.mu.Lock()
			p := l.of[from.Port]
			if p == nil {
				p = paths[l.rng.IntN(len(paths))]
				l.of[from.Port] = p
			}
			k := l.count[from.Port]
			l.count[from.Port]++
			lost := p.loss > 0 && l.rng.Float64() < p.loss
			rtt := p.rtt + p.extras
			if p.every > 0 && k%p.every == p.every-1 {
				rtt = p.spike + p.extras
			}
			l.mu.Unlock()
			if lost {
				continue
			}
			b := append([]byte(nil), buf[:n]...)
			if IsProbe(b) {
				Answer(b)
			}
			time.AfterFunc(rtt, func() { _, _ = c.WriteToUDP(b, from) })
		}
	}()
	return l
}

func (l *lottery) addr() netip.AddrPort { return l.c.LocalAddr().(*net.UDPAddr).AddrPort() }

func (l *lottery) pathOf(port int) *path {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.of[port]
}

// ports is every source port heard so far.
func (l *lottery) ports() map[int]bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[int]bool{}
	for p := range l.of {
		out[p] = true
	}
	return out
}

// pings sends n game datagrams through send, 5 ms apart, and returns what came back on recv, scored as the pick scores.
func pings(t *testing.T, send func([]byte) error, recv *net.UDPConn, n int) Times {
	t.Helper()
	start := time.Now()
	sent := make([]time.Duration, n)
	var got []time.Duration
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 64)
		_ = recv.SetReadDeadline(time.Now().Add(time.Duration(n)*5*time.Millisecond + 300*time.Millisecond))
		for len(got) < n {
			k, err := recv.Read(buf)
			if err != nil {
				return
			}
			if k == 5 && string(buf[:4]) == "ping" && int(buf[4]) < n {
				got = append(got, time.Since(start)-sent[buf[4]])
			}
		}
	}()
	for i := range n {
		sent[i] = time.Since(start)
		if err := send([]byte{'p', 'i', 'n', 'g', byte(i)}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	<-done
	_ = recv.SetReadDeadline(time.Time{})
	slices.Sort(got)
	return Times{Sent: n, Answers: got}
}

// Simulated joins through the lottery: the pick keeps the best path its sockets drew, and the game's pings through the
// bridge beat those of a game sent straight on (one socket, one random path).
// Catches: a pick that measures well in a quiet test and still keeps a slow, jittery or lossy path under the lottery.
func TestSimulatedJoinsPickTheBestPathTheyDrew(t *testing.T) {
	fast(t)
	const joins = 30
	l := newLottery(t, 7)
	right := 0
	var picked, direct []Times
	for j := range joins {
		before := l.ports()
		cs, times, err := Choose(context.Background(), l.addr(), 8, 3)
		if err != nil {
			t.Fatalf("join %d: %v", j, err)
		}
		c := cs[0]
		bestRank := len(paths)
		for port := range l.ports() {
			if !before[port] {
				bestRank = min(bestRank, l.pathOf(port).rank)
			}
		}
		got := l.pathOf(portOf(c))
		if got.rank == bestRank {
			right++
		} else {
			for _, tm := range times {
				t.Logf("  sent %d answers %d loss %.2f median %v score %v", tm.Sent, len(tm.Answers), tm.Loss(), tm.Median(), tm.Score())
			}
			t.Logf("join %d kept %s, a better path was drawn", j, got.name)
		}
		game, _ := bridgeTo(t, l.addr(), cs, 8)
		picked = append(picked, pings(t, func(b []byte) error { _, err := game.Write(b); return err }, game, 40))
		straight, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(l.addr()))
		if err != nil {
			t.Fatal(err)
		}
		direct = append(direct, pings(t, func(b []byte) error { _, err := straight.Write(b); return err }, straight, 40))
		straight.Close()
	}
	// what the game felt: its median ping, the spikes (90th percentile) and the share lost, averaged over the joins
	type felt struct {
		median, p90 time.Duration
		loss        float64
	}
	mean := func(ts []Times) (f felt) {
		for _, x := range ts {
			if len(x.Answers) > 0 {
				f.median += x.Median()
				f.p90 += x.at(0.9)
			}
			f.loss += x.Loss()
		}
		n := len(ts)
		return felt{f.median / time.Duration(n), f.p90 / time.Duration(n), f.loss / float64(n)}
	}
	p, d := mean(picked), mean(direct)
	t.Logf("%d of %d joins kept the best path they drew", right, joins)
	t.Logf("the game through the pick: ping %v, spikes %v, lost %.1f%%", p.median.Round(time.Millisecond/10), p.p90.Round(time.Millisecond/10), p.loss*100)
	t.Logf("the game sent straight:    ping %v, spikes %v, lost %.1f%%", d.median.Round(time.Millisecond/10), d.p90.Round(time.Millisecond/10), d.loss*100)
	if right < joins*9/10 {
		t.Errorf("only %d of %d joins kept the best path they drew, want 90%%", right, joins)
	}
	if p.p90 >= d.p90 || p.loss >= d.loss {
		t.Errorf("the pick's game (spikes %v, lost %.1f%%) is no better than straight (%v, %.1f%%)", p.p90, p.loss*100, d.p90, d.loss*100)
	}
}

// The path the game is on slows down in a match (congestion): the bridge moves the game to a spare, and its pings are back
// near the spare's.
// Catches: a bridge that keeps a route that went bad after the join, until the player restarts the game.
func TestSimulatedCongestionMovesTheMatchToASpare(t *testing.T) {
	fast(t)
	watchRoutes()
	MonitorEvery, Wait = 20*time.Millisecond, 250*time.Millisecond
	l := newLottery(t, 11)
	var cs []Conn
	for range 20 { // join until the pick lands on the fast path
		var err error
		if cs, _, err = Choose(context.Background(), l.addr(), 8, 3); err != nil {
			t.Fatal(err)
		}
		if l.pathOf(portOf(cs[0])).name == "fast" {
			break
		}
		for _, c := range cs {
			c.Close()
		}
		cs = nil
	}
	if cs == nil {
		t.Skip("no join drew the fast path")
	}
	game, log := bridgeTo(t, l.addr(), cs, 8)
	send := func(b []byte) error { _, err := game.Write(b); return err }
	before := pings(t, send, game, 30).Median()
	l.mu.Lock()
	paths[0].extras = 80 * time.Millisecond // the fast path congests
	l.mu.Unlock()
	t.Cleanup(func() { l.mu.Lock(); paths[0].extras = 0; l.mu.Unlock() }) // the lottery's goroutine reads it under l.mu
	during := pings(t, send, game, 30).Median()
	deadline := time.Now().Add(15 * time.Second)
	for !strings.Contains(log.String(), "moved") { // mid-match, as soon as a spare is clearly better
		if time.Now().After(deadline) {
			t.Fatalf("the bridge never moved off the congested path; log %q", log.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	after := pings(t, send, game, 30).Median()
	t.Logf("game ping %v on the fast path, %v once it congested, %v after the move", before, during, after)
	if after >= during-30*time.Millisecond {
		t.Errorf("after the move the game ping is %v, want well under the congested %v", after, during)
	}
}
