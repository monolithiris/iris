// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"context"
	"io"
	"net"
	"net/netip"
	"testing"
	"time"

	"openwatch/internal/gameroute"
	"openwatch/internal/logx"
)

// The game server sends a launcher's route probes back, so the launcher can pick its fastest socket; nothing counts them as drops.
// Catches: a server whose read loop drops the probes as datagrams of no link, which leaves every launcher without a route.
func TestTheServerAnswersRouteProbes(t *testing.T) {
	t.Parallel()
	s := New(Config{Log: logx.New(io.Discard), Host: "127.0.0.1"})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	best, times, err := gameroute.Choose(ctx, netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(s.Port())), 3, 1)
	if err != nil {
		t.Fatalf("Choose: %v (times %v)", err, times)
	}
	best[0].Close()
	if n := s.drops.count[dropNotLink].Load(); n != 0 {
		t.Fatalf("%d probes counted as datagrams of no link", n)
	}
}

// With the switch off the server answers no probe, so every launcher lets its game come straight to the server.
// Catches: an off switch that still answers, which leaves no way to turn the routes off for all players at once.
func TestTheRouteProbesSwitchOffLeavesThemUnanswered(t *testing.T) {
	t.Parallel()
	s := New(Config{Log: logx.New(io.Discard), Host: "127.0.0.1", RouteProbes: func() string { return "off" }})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	best, _, err := gameroute.Choose(context.Background(), netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), uint16(s.Port())), 2, 1)
	if err != gameroute.ErrNoAnswer || best != nil {
		t.Fatalf("Choose: %v, %v; want ErrNoAnswer", best, err)
	}
}

// The server answers a launcher's probe with an answer and never answers an answer, so a probe spoofed from one server's game
// port to another's is answered once and goes no further.
// Catches: a server that sends every probe-shaped datagram back as it came: two of them would pass one back and forth for good.
func TestTheServerAnswersNoRouteAnswer(t *testing.T) {
	t.Parallel()
	s := New(Config{Log: logx.New(io.Discard), Host: "127.0.0.1"})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	c, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: s.Port()})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ask := []byte("OWROUTE1\x00\x00\x00\x07\x00\x00\x00\x01")
	if !gameroute.IsProbe(ask) {
		t.Fatal("the test's ask is no probe")
	}
	buf := make([]byte, 64)
	_, _ = c.Write(ask)
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, err := c.Read(buf)
	if err != nil || n != len(ask) || gameroute.IsProbe(buf[:n]) || string(buf[8:n]) != string(ask[8:]) {
		t.Fatalf("the server answered % x, %v; want the probe back as an answer", buf[:n], err)
	}
	_, _ = c.Write(buf[:n]) // its own answer, as from another server
	_ = c.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if n, err := c.Read(buf); err == nil {
		t.Fatalf("the server answered an answer: % x", buf[:n])
	}
}
