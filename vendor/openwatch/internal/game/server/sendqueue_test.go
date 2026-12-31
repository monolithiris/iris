// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/logx"
)

// addrConn is a socket that notes each datagram by the address it went to; slow holds up every 50th send, as the system held
// sends up in a 12-player match.
type addrConn struct {
	net.PacketConn
	mu   sync.Mutex
	got  map[string][][]byte
	n    int
	slow bool
}

func (c *addrConn) WriteTo(b []byte, to net.Addr) (int, error) {
	c.mu.Lock()
	c.n++
	if c.slow && c.n%50 == 0 {
		time.Sleep(time.Millisecond)
	}
	c.got[to.String()] = append(c.got[to.String()], slices.Clone(b))
	c.mu.Unlock()
	return len(b), nil
}

// sendAll has three runners of two links each write seeded datagrams of seeded sizes through Client.write, the switch changing
// under them when flip is set; it returns what the socket got per link and what the links noted.
func sendAll(t *testing.T, queued, flip bool) (map[string][][]byte, []string) {
	conn := &addrConn{got: map[string][][]byte{}, slow: queued}
	s := &Server{conn: conn, cfg: Config{Log: logx.New(&bytes.Buffer{})}}
	var value atomic.Pointer[string]
	on := "on"
	value.Store(&on)
	if queued {
		s.sendq = newSendQueue(conn, func() string { return *value.Load() }, s.cfg.Log, &s.drops)
	}
	const runners, links, each = 3, 2, 650 // fewer than the queue holds: a slow socket loses none
	clients := make([][]*Client, runners)
	for r := range clients {
		run := &runner{}
		for l := range links {
			addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 20000 + r*links + l}
			clients[r] = append(clients[r], &Client{runner: run, server: s, addr: addr, player: pingPlayer{name: fmt.Sprint("P", r, l)}, open: true})
		}
	}
	var wg sync.WaitGroup
	for r := range clients {
		wg.Go(func() {
			rng := rand.New(rand.NewPCG(uint64(r), 7))
			now := time.Unix(1000, 0)
			for i := range each * links {
				c := clients[r][rng.IntN(links)]
				data := make([]byte, 1+rng.IntN(1200))
				for k := range data {
					data[k] = byte(rng.Uint32())
				}
				c.write(c.seq, data, now.Add(time.Duration(i)*time.Microsecond))
				c.seq++
			}
		})
	}
	var done atomic.Bool
	flips := 0
	if flip { // the switch goes on and off while the runners write, as an admin's does
		go func() { wg.Wait(); done.Store(true) }()
		for ; !done.Load(); flips++ {
			v := []string{"on", "off", ""}[flips%3]
			value.Store(&v)
			runtime.Gosched()
		}
	}
	wg.Wait()
	s.sendq.close()
	if n := s.drops.count[dropSendFull].Load(); n != 0 {
		t.Fatalf("%d datagrams lost to a full queue", n)
	}
	var noted []string // what the runner notes of each send: its leaving, the bytes and the count
	for r := range clients {
		noted = append(noted, fmt.Sprint("sentBytes ", clients[r][0].runner.timing.sentBytes))
		for _, c := range clients[r] {
			noted = append(noted, fmt.Sprint(c.addr, " sent ", c.ping.sent, " ", c.sent))
		}
	}
	return conn.got, noted
}

// Catches: the send goroutine changing a datagram's bytes, a link's order or what the runner notes of a send (the leaving of its
// round trip, the bytes sent, the count of the ping line), against the runners writing their own; also while the switch goes on
// and off under them and the socket holds sends up.
func TestTheSendQueueSendsWhatTheRunnersWouldInTheirOrder(t *testing.T) {
	direct, directNoted := sendAll(t, false, false)
	if len(direct) != 6 {
		t.Fatalf("%d links got datagrams, want 6", len(direct))
	}
	for _, flip := range []bool{false, true} {
		got, noted := sendAll(t, true, flip)
		if len(got) != len(direct) {
			t.Fatalf("flip %v: %d links got datagrams, want %d", flip, len(got), len(direct))
		}
		for addr, want := range direct {
			if !slices.EqualFunc(got[addr], want, bytes.Equal) {
				t.Fatalf("flip %v: %s got %d datagrams other than the %d the runner wrote, or in another order", flip, addr, len(got[addr]), len(want))
			}
		}
		if !slices.Equal(noted, directNoted) {
			t.Fatalf("flip %v: the runners noted other sends", flip)
		}
	}
}

// gateConn is a socket whose sends wait for the gate, or fail with err.
type gateConn struct {
	net.PacketConn
	gate chan struct{}
	err  error
	n    atomic.Int32
}

func (c *gateConn) WriteTo(b []byte, _ net.Addr) (int, error) {
	if c.gate != nil {
		<-c.gate
	}
	c.n.Add(1)
	return len(b), c.err
}

// Catches: a send the system holds up holding the tick up; a full queue waiting for the socket instead of losing the datagram as a
// full socket buffer does; the stop closing the port on datagrams that still wait.
func TestAHeldUpSendHoldsUpNoRunnerAndAFullQueueLosesWhatIsPastIt(t *testing.T) {
	conn := &gateConn{gate: make(chan struct{})}
	s := &Server{conn: conn}
	s.sendq = newSendQueue(conn, nil, logx.New(&bytes.Buffer{}), &s.drops)
	c := &Client{runner: &runner{}, server: s, addr: &net.UDPAddr{}, player: pingPlayer{name: "Alpha"}, open: true}
	const over = 10
	began := time.Now()
	for i := range sendQueueSize + 1 + over { // one in the held-up send, the queue's, and some past it
		c.write(uint32(i), []byte{byte(i)}, began)
	}
	if took := time.Since(began); took > time.Second {
		t.Fatalf("the writes took %v with the socket held up", took)
	}
	close(conn.gate)
	s.sendq.close()
	if n := s.drops.count[dropSendFull].Load(); n < over || n > over+1 { // the first may not have left the queue yet
		t.Fatalf("%d lost to the full queue, want %d", n, over)
	}
	if sent, lost := int(conn.n.Load()), int(s.drops.count[dropSendFull].Load()); sent+lost != sendQueueSize+1+over {
		t.Fatalf("%d sent and %d lost of %d: the stop left some unsent", sent, lost, sendQueueSize+1+over)
	}
}

// Catches: a failed send going unlogged, or logged otherwise than the runner logged it, once the send goroutine writes it.
func TestAFailedSendIsLoggedAsTheRunnerLoggedIt(t *testing.T) {
	var lines [2]bytes.Buffer
	for i, queued := range []bool{false, true} {
		conn := &gateConn{err: errors.New("no route")}
		s := &Server{conn: conn, cfg: Config{Log: logx.New(&lines[i])}}
		if queued {
			s.sendq = newSendQueue(conn, nil, s.cfg.Log, &s.drops)
		}
		c := &Client{runner: &runner{}, server: s, addr: &net.UDPAddr{IP: net.IPv4(10, 0, 0, 2), Port: 3074}, player: pingPlayer{name: "Alpha"}, open: true}
		c.write(0, []byte{1}, time.Now())
		s.sendq.close()
	}
	direct, queued := lines[0].String(), lines[1].String()
	if !strings.Contains(direct, "[game 10.0.0.2:3074 Alpha] [!] send failed: no route") || stripTime(direct) != stripTime(queued) {
		t.Fatalf("direct %q, queued %q", direct, queued)
	}
}

// stripTime is a log line without what comes before its first "[".
func stripTime(line string) string { return line[strings.Index(line, "["):] }

// Catches: the switch off still handing datagrams over, or a stopped server's goroutine taking writes it will never send.
func TestTheSendQueueOffOrStoppedWritesDirectly(t *testing.T) {
	q := newSendQueue(&gateConn{}, func() string { return "off" }, logx.New(&bytes.Buffer{}), &drops{})
	if q.takes() {
		t.Fatal("handed over with the switch off")
	}
	q.on = nil
	q.close()
	if q.takes() {
		t.Fatal("handed over after the stop")
	}
	var none *sendQueue
	if none.takes() {
		t.Fatal("a server with no goroutines handed over")
	}
}

// The queue sends what a datagram held when it was handed over: its runner seals the next one in the same room at once.
func TestTheSendQueueKeepsItsOwnBytes(t *testing.T) {
	conn := &addrConn{got: map[string][][]byte{}, slow: true}
	s := &Server{cfg: Config{Log: logx.New(&bytes.Buffer{})}}
	q := newSendQueue(conn, nil, s.cfg.Log, &s.drops)
	to := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 20000}
	room := make([]byte, 1200)
	for i := range 500 {
		data := room[:1+(i*37)%1200]
		for k := range data {
			data[k] = byte(i)
		}
		q.hand(data, to, "P")
	}
	q.close()
	got := conn.got[to.String()]
	if len(got) != 500 {
		t.Fatalf("%d datagrams sent, want 500", len(got))
	}
	for i, data := range got {
		if !bytes.Equal(data, bytes.Repeat([]byte{byte(i)}, 1+(i*37)%1200)) {
			t.Fatalf("datagram %d is not what was handed over", i)
		}
	}
}
