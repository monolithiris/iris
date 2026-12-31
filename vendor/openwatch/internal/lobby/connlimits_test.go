// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package lobby

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"openwatch/internal/jamhandshake"
	"openwatch/internal/services"
)

type recLog struct {
	mu    sync.Mutex
	lines []string
}

func (l *recLog) Infof(f string, a ...any) { l.add(f, a) }
func (l *recLog) Warnf(f string, a ...any) { l.add(f, a) }
func (l *recLog) add(f string, a []any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, fmt.Sprintf(f, a...))
}
func (l *recLog) refusals() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, s := range l.lines {
		if strings.Contains(s, "refused") {
			n++
		}
	}
	return n
}

func connServer(settings Settings, clock *time.Time) (*Server, *recLog) {
	l := &recLog{}
	s := New(settings, Deps{Log: l, Clock: func() time.Time { return *clock }})
	return s, l
}

// A NAT with a full match of players (each reconnecting) fits under the per-address cap; an address past it is refused, and a
// release makes room again.
// Catches: one address opening any number of lobby connections.
func TestConnectionsPerAddressAreCapped(t *testing.T) {
	now := time.Unix(1000, 0)
	s, _ := connServer(Settings{}, &now)
	nat := netip.MustParseAddr("192.168.1.9")
	for i := 0; i < 24; i++ { // 12 players, two connections each
		if err := s.holdConnection(nat); err != nil {
			t.Fatalf("NAT connection %d refused: %v", i, err)
		}
	}
	for i := 24; i < DefaultConnectionsPerAddress; i++ {
		if err := s.holdConnection(nat); err != nil {
			t.Fatalf("connection %d refused under the cap: %v", i, err)
		}
	}
	if err := s.holdConnection(nat); err != errBusyAddress {
		t.Fatalf("connection past the cap: %v", err)
	}
	if err := s.holdConnection(netip.MustParseAddr("203.0.113.7")); err != nil {
		t.Fatalf("another address refused: %v", err)
	}
	s.releaseConnection(nat)
	if err := s.holdConnection(nat); err != nil {
		t.Fatalf("no room after a release: %v", err)
	}
}

// Loopback (the local game, a proxy) is not held to the per-address cap but is to the global one.
func TestGlobalConnectionCap(t *testing.T) {
	now := time.Unix(1000, 0)
	s, _ := connServer(Settings{MaxConnections: 50}, &now)
	lo := netip.MustParseAddr("127.0.0.1")
	for i := 0; i < 50; i++ {
		if err := s.holdConnection(lo); err != nil {
			t.Fatalf("loopback connection %d refused: %v", i, err)
		}
	}
	if err := s.holdConnection(netip.MustParseAddr("198.51.100.1")); err != errBusyServer {
		t.Fatalf("past the global cap: %v", err)
	}
	s.releaseConnection(lo)
	if err := s.holdConnection(netip.MustParseAddr("198.51.100.1")); err != nil {
		t.Fatalf("no room after a release: %v", err)
	}
}

type addrConn struct {
	net.Conn
	addr net.Addr
}

func (c addrConn) RemoteAddr() net.Addr { return c.addr }

type observedReadConn struct {
	addrConn
	read bool
}

func (c *observedReadConn) Read([]byte) (int, error) {
	c.read = true
	return 0, io.EOF
}

func TestLoopbackAdmissionPrecedesSocketReadAndHandshakeSlot(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	remote := netip.MustParseAddrPort("127.0.0.1:5000")
	conn := &observedReadConn{addrConn: addrConn{a, net.TCPAddrFromAddrPort(remote)}}
	now := time.Unix(1000, 0)
	s, _ := connServer(Settings{}, &now)
	admitted := false
	s.admit = func(net.Conn) error {
		admitted = true
		if s.openTotal != 1 {
			t.Error("connection cap does not cover the admission check")
		}
		if s.handshakes[remote.Addr()] != 0 {
			t.Error("connection occupied a handshake slot before admission")
		}
		return errors.New("unregistered local process")
	}

	if err := s.handleConnection(conn); err != nil {
		t.Errorf("handleConnection returned %v", err)
	}
	if !admitted || conn.read {
		t.Fatalf("admission ran = %t, socket read = %t, want true, false", admitted, conn.read)
	}
}

func TestRemoteLobbyStatusWithLocalAdmission(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if err := b.SetDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	remote := netip.MustParseAddrPort("192.0.2.1:5000")
	s := New(Settings{}, Deps{
		Social: services.NewSocial(nil, nil, nil, nil),
		Admit: func(net.Conn) error {
			return errors.New("unregistered local process")
		},
	})
	result := make(chan error, 1)
	go func() {
		defer a.Close()
		result <- s.handleConnection(addrConn{a, net.TCPAddrFromAddrPort(remote)})
	}()

	const nonce = "test nonce12"
	if _, err := io.WriteString(b, jamhandshake.LobbyStatusHello+nonce); err != nil {
		t.Fatal(err)
	}
	const want = "OWLR1" + nonce + "\x00\x00\x00\x00"
	var response [len(want)]byte
	if _, err := io.ReadFull(b, response[:]); err != nil {
		t.Fatal(err)
	}
	if got := string(response[:]); got != want {
		t.Errorf("remote status reply = %q, want %q", got, want)
	}
	if err := <-result; err != nil {
		t.Fatalf("remote status request failed: %v", err)
	}
}

// A connection past a cap is closed with no handshake and no "Incoming connection" line; the refusal is named once a minute
// per address, not per connection.
func TestRefusedConnectionIsLoggedOncePerMinute(t *testing.T) {
	now := time.Unix(1000, 0)
	s, log := connServer(Settings{MaxConnections: 1}, &now)
	other := netip.MustParseAddr("10.9.9.9")
	if err := s.holdConnection(other); err != nil {
		t.Fatal(err)
	}
	try := func() {
		a, b := net.Pipe()
		defer a.Close()
		defer b.Close()
		c := addrConn{a, net.TCPAddrFromAddrPort(netip.MustParseAddrPort("203.0.113.7:5000"))}
		if err := s.handleConnection(c); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 1000; i++ {
		try()
	}
	if n := log.refusals(); n != 1 {
		t.Fatalf("%d refusal lines for 1000 connections", n)
	}
	for _, l := range log.lines {
		if strings.Contains(l, "Incoming") {
			t.Fatalf("a refused connection was accepted: %s", l)
		}
	}
	now = now.Add(ConnectionLogGap + time.Second)
	try()
	if n := log.refusals(); n != 2 {
		t.Fatalf("%d refusal lines after a minute", n)
	}
	if s.openTotal != 1 {
		t.Fatalf("refused connections left %d held", s.openTotal)
	}
}
