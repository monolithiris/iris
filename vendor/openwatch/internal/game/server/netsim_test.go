// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openwatch/internal/logx"
)

func listen(t *testing.T) net.PacketConn {
	t.Helper()
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func fixed(spec string) func() string { return func() string { return spec } }

// readWithin is the conn's next datagram within wait; false when none came.
func readWithin(conn net.PacketConn, wait time.Duration) (string, net.Addr, bool) {
	type got struct {
		s    string
		from net.Addr
		err  error
	}
	ch := make(chan got, 1)
	go func() {
		buf := make([]byte, 64)
		n, from, err := conn.ReadFrom(buf)
		ch <- got{string(buf[:n]), from, err}
	}()
	select {
	case g := <-ch:
		return g.s, g.from, g.err == nil
	case <-time.After(wait):
		return "", nil, false
	}
}

func TestTheBadNetworkDelaysBothWaysAndKeepsTheBytes(t *testing.T) {
	t.Parallel()
	raw, peer := listen(t), listen(t)
	conn := newSimConn(raw, fixed("200,0,0"))
	defer conn.Close()

	began := time.Now()
	if _, err := peer.WriteTo([]byte("in"), raw.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	got, from, ok := readWithin(conn, 5*time.Second)
	if !ok || got != "in" {
		t.Fatalf("read %q", got)
	}
	if took := time.Since(began); took < 90*time.Millisecond {
		t.Errorf("in after %v, want half the ping", took)
	}

	began = time.Now()
	if _, err := conn.WriteTo([]byte("out"), from); err != nil {
		t.Fatal(err)
	}
	got, _, ok = readWithin(peer, 5*time.Second)
	if !ok || got != "out" {
		t.Fatalf("peer read %q", got)
	}
	if took := time.Since(began); took < 90*time.Millisecond {
		t.Errorf("out after %v, want half the ping", took)
	}
}

func TestTheBadNetworkLosesItsShareBothWays(t *testing.T) {
	t.Parallel()
	raw, peer := listen(t), listen(t)
	conn := newSimConn(raw, fixed("0,0,1"))
	defer conn.Close()
	if _, err := conn.WriteTo([]byte("gone"), peer.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	if got, _, ok := readWithin(peer, 100*time.Millisecond); ok {
		t.Errorf("%q went out at a loss of 1", got)
	}
	if _, err := peer.WriteTo([]byte("gone"), raw.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	if got, _, ok := readWithin(conn, 100*time.Millisecond); ok {
		t.Errorf("%q came in at a loss of 1", got)
	}
}

// Jitter moves the arrivals but keeps their order, both ways: a route's queue does not reorder, and the link drops a datagram
// that comes after a later one.
func TestTheBadNetworksJitterKeepsTheOrder(t *testing.T) {
	t.Parallel()
	raw, peer := listen(t), listen(t)
	conn := newSimConn(raw, fixed("20,60,0"))
	defer conn.Close()
	const n = 40
	for i := range n {
		peer.WriteTo([]byte{byte(i)}, raw.LocalAddr())
		conn.WriteTo([]byte{byte(i)}, peer.LocalAddr())
		time.Sleep(time.Millisecond)
	}
	for _, c := range []net.PacketConn{conn, peer} {
		for i := range n {
			got, _, ok := readWithin(c, 2*time.Second)
			if !ok || got != string([]byte{byte(i)}) {
				t.Fatalf("datagram %d: got %q (%v)", i, got, ok)
			}
		}
	}
}

// The switch applies while the socket runs: on, the datagrams wait; off again, they go at once.
func TestTheBadNetworkFollowsItsSwitch(t *testing.T) {
	t.Parallel()
	raw, peer := listen(t), listen(t)
	var spec atomic.Value
	spec.Store("")
	conn := newSimConn(raw, func() string { return spec.Load().(string) })
	defer conn.Close()
	trip := func() time.Duration {
		began := time.Now()
		peer.WriteTo([]byte("x"), raw.LocalAddr())
		_, from, ok := readWithin(conn, 5*time.Second)
		if !ok {
			t.Fatal("nothing came in")
		}
		conn.WriteTo([]byte("y"), from)
		if _, _, ok := readWithin(peer, 5*time.Second); !ok {
			t.Fatal("nothing went out")
		}
		return time.Since(began)
	}
	if d := trip(); d > 60*time.Millisecond {
		t.Errorf("off: a round trip of %v", d)
	}
	spec.Store("300,0,0")
	if d := trip(); d < 280*time.Millisecond {
		t.Errorf("on at 300 ms: a round trip of %v", d)
	}
	spec.Store("")
	if d := trip(); d > 60*time.Millisecond {
		t.Errorf("off again: a round trip of %v", d)
	}
}

func TestABadNetworkValueItCannotReadIsNone(t *testing.T) {
	for _, v := range []string{"", "x", "80", "80,5", "-1,0,0", "80,5,2", "0,0,0"} {
		if _, on := parseNetSim(v); on {
			t.Errorf("%q is a network", v)
		}
	}
	if n, on := parseNetSim("100,15,0.01"); !on || n.ping != 100*time.Millisecond || n.jitter != 15*time.Millisecond || n.loss != 0.01 {
		t.Errorf("100,15,0.01 is %+v %v", n, on)
	}
}

func TestAClosedBadNetworkEndsItsReader(t *testing.T) {
	t.Parallel()
	conn := newSimConn(listen(t), fixed(""))
	conn.Close()
	if _, _, err := conn.ReadFrom(make([]byte, 16)); !errors.Is(err, net.ErrClosed) {
		t.Errorf("read after close: %v", err)
	}
}

// The game server's own socket is behind the switch: a datagram from a game reaches the read loop only after the delay.
func TestTheServersSocketIsBehindTheBadNetwork(t *testing.T) {
	t.Parallel()
	s := New(Config{Log: logx.New(io.Discard), Host: "127.0.0.1", NetSim: fixed("300,0,0")})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	peer := listen(t)
	began := time.Now()
	peer.WriteTo(datagramOf(77), &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: s.Port()})
	for s.drops.count[dropUnknown].Load() == 0 { // no match has connection 77: the loop counts it when it reads it
		if time.Since(began) > 5*time.Second {
			t.Fatal("the datagram never reached the read loop")
		}
		time.Sleep(time.Millisecond)
	}
	if took := time.Since(began); took < 140*time.Millisecond {
		t.Fatalf("the read loop had the datagram after %v, want half the 300 ms ping", took)
	}
}

// Each value the switch takes is said once in the log, the one at the start too: a run's log shows the network it ran under.
func TestTheBadNetworkSaysEachValueOnce(t *testing.T) {
	var spec atomic.Value
	spec.Store("")
	conn := newSimConn(listen(t), func() string { return spec.Load().(string) })
	defer conn.Close()
	var lines []string
	conn.logf = func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }
	conn.sim()
	conn.sim()
	spec.Store("100,15,0.01")
	conn.sim()
	conn.sim()
	if len(lines) != 2 || !strings.Contains(lines[0], "off") || !strings.Contains(lines[1], `"100,15,0.01"`) {
		t.Fatalf("lines %q, want the start's off and the new value once each", lines)
	}
}
