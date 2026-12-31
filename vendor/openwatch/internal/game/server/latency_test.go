// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"bytes"
	"net"
	"testing"
	"time"
)

// countConn is a socket that notes the datagrams written to it.
type countConn struct {
	net.PacketConn
	written [][]byte
}

func (c *countConn) WriteTo(b []byte, _ net.Addr) (int, error) {
	c.written = append(c.written, b)
	return len(b), nil
}

// floorMatch is a match with a minimum latency (LatencyFloor).
type floorMatch struct {
	Match
	floor time.Duration
}

func (m floorMatch) MinimumLatency() time.Duration { return m.floor }

func latencyClient(match Match) (*Client, *countConn) {
	conn := &countConn{}
	return &Client{runner: &runner{}, server: &Server{conn: conn}, addr: &net.UDPAddr{}, match: match, open: true}, conn
}

// sendAt is Client.send's ending: a sealed datagram is held back or written.
func sendAt(c *Client, seq uint32, now time.Time) {
	if !c.holdBack(seq, []byte{byte(seq)}, now) {
		c.write(seq, []byte{byte(seq)}, now)
	}
}

// Catches: a held datagram that shares the buffer the next one is sealed into (Client.send) goes out with the later one's bytes.
func TestAHeldDatagramKeepsItsBytesWhenTheBufferIsUsedAgain(t *testing.T) {
	const floor = 60 * time.Millisecond
	now := time.Unix(1000, 0)
	c, conn := latencyClient(floorMatch{floor: floor})
	buffer := []byte{1}
	c.holdBack(1, buffer, now)
	buffer[0] = 2
	c.holdBack(2, buffer, now)
	c.flushHeld(now.Add(floor + time.Millisecond))
	if len(conn.written) != 2 || conn.written[0][0] != 1 || conn.written[1][0] != 2 {
		t.Errorf("sent %v, want the bytes 1 and 2", conn.written)
	}
}

// A match with a minimum latency holds the datagrams of an open link back until the floor has passed and then sends them
// in order; before the link is open (the handshake) and without a floor they go at once (main's latency_test).
func TestAMinimumLatencyHoldsTheDatagramsOfAnOpenLinkBack(t *testing.T) {
	const floor = 60 * time.Millisecond
	now := time.Unix(1000, 0)
	c, conn := latencyClient(floorMatch{floor: floor})
	c.open = false
	sendAt(c, 0, now)
	if len(conn.written) != 1 {
		t.Fatalf("the handshake was held: %d written", len(conn.written))
	}
	c.open = true
	sendAt(c, 1, now)
	sendAt(c, 2, now.Add(time.Millisecond))
	c.flushHeld(now.Add(floor - time.Millisecond))
	if len(conn.written) != 1 {
		t.Fatalf("got %d datagrams before the floor of %v, want them held", len(conn.written)-1, floor)
	}
	c.flushHeld(now.Add(floor + time.Millisecond))
	if len(conn.written) != 3 || conn.written[1][0] != 1 || conn.written[2][0] != 2 {
		t.Fatalf("got %v after the floor, want datagrams 1 and 2 in order", conn.written[1:])
	}

	plain, out := latencyClient(nil)
	sendAt(plain, 0, now)
	if len(out.written) != 1 {
		t.Fatal("without a minimum latency a datagram was held")
	}
}

// A link whose own round trip is over the floor is held back no more: the floor is a minimum, not an addition.
func TestALinkSlowerThanTheFloorSendsAtOnce(t *testing.T) {
	const floor = 30 * time.Millisecond
	now := time.Unix(1000, 0)
	c, conn := latencyClient(floorMatch{floor: floor})
	c.write(5, []byte{5}, now)
	c.sampleRoundTrip(6, now.Add(3*floor)) // the game acks it a round trip of 3 floors after it left
	if got := c.roundTrip(); got != 3*floor {
		t.Fatalf("got a round trip of %v, want %v", got, 3*floor)
	}
	sendAt(c, 6, now.Add(3*floor))
	if len(conn.written) != 2 {
		t.Fatalf("a link with a round trip over the floor of %v was held back", floor)
	}
}

// The server's own floor (Config.Latency, OW174_LATENCY_MS) holds every open link's datagrams back as a match's does, the
// higher of the two winning: a test server plays as a far client would (tools/autotest.py --latency).
func TestTheServersLatencyFloorHoldsEveryGameBack(t *testing.T) {
	t.Parallel()
	const floor = 230 * time.Millisecond
	now := time.Unix(1000, 0)
	for _, match := range []Match{nil, floorMatch{floor: 40 * time.Millisecond}} {
		c, conn := latencyClient(match)
		c.server.cfg.Latency = floor
		sendAt(c, 1, now)
		c.flushHeld(now.Add(floor - time.Millisecond))
		if len(conn.written) != 0 {
			t.Fatalf("match %v: a datagram went before the server's floor of %v", match, floor)
		}
		c.flushHeld(now.Add(floor))
		if len(conn.written) != 1 {
			t.Fatalf("match %v: the datagram did not go at the server's floor of %v", match, floor)
		}
	}
	for value, want := range map[string]time.Duration{"230": floor, " 120 ": 120 * time.Millisecond, "": 0, "-5": 0, "x": 0, "5000": 0} {
		if got := LatencyFromEnv(func(string) string { return value }); got != want {
			t.Errorf("%s=%q is a floor of %v, want %v", EnvLatency, value, got, want)
		}
	}
}

// A command may claim the view delay its client's lead behind the newest frame gives it: a stall or a jitter raises that lead and
// the client's spring lets it down over seconds, so the limit keeps the highest round trip of the last
// seconds, not the lowest of the last few samples. Catches: live 2026-12-04, claims held to the lowest round trip plus 200 ms 1.2
// to 1.5 s after the round trip jumped (Aether 46 to 325 ms, held to 249 ms).
func TestAViewDelayClaimAfterAStallIsHeldToTheStallsRoundTrip(t *testing.T) {
	t.Parallel()
	c := pingClient("Alpha", &bytes.Buffer{})
	t0 := time.Unix(5000, 0)
	seq := uint32(1)
	at := func(d time.Duration, trip time.Duration) {
		sample(c, seq, trip, t0.Add(d))
		seq++
	}
	for i := range 20 {
		at(time.Duration(i)*16*time.Millisecond, 50*time.Millisecond)
	}
	at(400*time.Millisecond, 325*time.Millisecond) // the stall
	for i := range 40 {                            // and the link as fast as before
		at(420*time.Millisecond+time.Duration(i)*16*time.Millisecond, 50*time.Millisecond)
	}
	c.heard = t0.Add(1600 * time.Millisecond)
	if limit, ok := c.viewDelayLimit(); !ok || limit != 525 {
		t.Errorf("1.2 s after the stall the limit is %d ms (%v), want 525: the stall's 325 ms and the margin", limit, ok)
	}
	c.heard = t0.Add(3500 * time.Millisecond)
	if limit, _ := c.viewDelayLimit(); limit != 250 {
		t.Errorf("3 s after the stall the limit is %d ms, want 250", limit)
	}
	at(3600*time.Millisecond, 1500*time.Millisecond) // one ack held back 1.5 s
	c.heard = t0.Add(3700 * time.Millisecond)
	if limit, _ := c.viewDelayLimit(); limit != 650 {
		t.Errorf("after a 1.5 s ack the limit is %d ms, want 650: the usual 50, at most 400 more (peakAboveMost), and the margin", limit)
	}
}
