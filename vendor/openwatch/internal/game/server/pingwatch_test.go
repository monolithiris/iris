// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"bytes"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"openwatch/internal/game/link"
	"openwatch/internal/logx"
)

type pingPlayer struct {
	Player
	name string
}

func (p pingPlayer) Name() string { return p.name }

// pingClient is a link whose log goes to the buffer.
func pingClient(name string, log *bytes.Buffer) *Client {
	return &Client{runner: &runner{}, server: &Server{cfg: Config{Log: logx.New(log)}}, addr: &net.UDPAddr{}, player: pingPlayer{name: name}, open: true}
}

// sample has the game ack the datagram seq, sent trip before now.
func sample(c *Client, seq uint32, trip time.Duration, now time.Time) {
	c.sent[seq%sentKept] = leftAt{seq, now.Add(-trip)}
	c.sampleRoundTrip(seq+1, now)
}

// Catches: a spike of a player's ping leaving no record of when it was or whose it was, and one spike filling the log.
func TestAJumpOfThePingIsToldOnceAWindowWithWhatTheServerWasDoing(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	c := pingClient("Alpha", &log)
	c.runner.datagramWait, c.runner.lastLate, c.runner.lastTook = 2*time.Millisecond, 3*time.Millisecond, 4*time.Millisecond
	now := time.Now()
	sample(c, 1, 40*time.Millisecond, now)
	sample(c, 2, 70*time.Millisecond, now) // what any network does
	if log.Len() != 0 {
		t.Fatalf("no jump told: %s", log.String())
	}
	sample(c, 3, 180*time.Millisecond, now)
	sample(c, 4, 200*time.Millisecond, now)
	got := log.String()
	if strings.Count(got, "jumped") != 1 || !strings.Contains(got, "Alpha") || !strings.Contains(got, "to 180 ms from about 40") ||
		!strings.Contains(got, "waited 2.0 ms") || !strings.Contains(got, "began 3.0 ms late and took 4.0 ms") {
		t.Fatalf("the log: %s", got)
	}
	if c.ping.jumps != 2 || c.ping.most != 200*time.Millisecond {
		t.Fatalf("the window: %+v", c.ping)
	}
}

// Catches: the last, held back ack of a game that is leaving being told as a spike of its ping.
func TestAGameLeavingIsNoJumpOfThePing(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	c := pingClient("Alpha", &log)
	c.closed = true // nothing is sent back, and the link has no match to leave
	now := time.Now()
	sample(c, 1, time.Millisecond, now)
	c.sent[2%sentKept] = leftAt{2, now.Add(-200 * time.Millisecond)}
	c.received(link.Packet{Ack: 3, Flags: link.FIN}, now)
	if strings.Contains(log.String(), "jumped") || c.ping.samples != 1 {
		t.Fatalf("%d samples, the log: %s", c.ping.samples, log.String())
	}
}

// Catches: a window's figures left out, or carried into the next, which hides when the ping was bad.
func TestEveryWindowSaysEachPlayersPingAndStartsAfresh(t *testing.T) {
	t.Parallel()
	var log bytes.Buffer
	a, b := pingClient("Bravo", &log), pingClient("Alpha", &log)
	r := &runner{server: a.server, clients: map[uint64]*Client{1: a, 2: b}}
	a.runner, b.runner = r, r
	now := time.Now()
	r.tellPings(now) // the first window begins
	sample(a, 1, 40*time.Millisecond, now)
	sample(a, 2, 60*time.Millisecond, now)
	a.ping.sent, a.ping.lost = 100, 3
	sample(b, 1, 20*time.Millisecond, now)
	r.tellPings(now.Add(timingEvery - time.Millisecond))
	if log.Len() != 0 {
		t.Fatalf("before its end: %s", log.String())
	}
	r.tellPings(now.Add(timingEvery))
	if got := log.String(); !strings.Contains(got, "Alpha 20/20; Bravo 50/60, 3 of 100 lost") {
		t.Fatalf("the window: %s", got)
	}
	log.Reset()
	r.tellPings(now.Add(2 * timingEvery))
	if log.Len() != 0 {
		t.Fatalf("a window with no sample: %s", log.String())
	}
}

// Catches: a jitter under the threshold told as a jump, a real jump missed, or more than one jump reported per window.
func TestARoundTripJumpsOnlyWellOverTheUsual(t *testing.T) {
	t.Parallel()
	const usual = 30 * time.Millisecond
	var w pingWatch
	// below the usual plus pingJump, and below twice the usual: not a jump.
	if w.add(usual+pingJump-time.Millisecond, usual) {
		t.Fatal("a small rise was told as a jump")
	}
	if w.add(2*usual, usual) {
		t.Fatal("twice the usual was told as a jump")
	}
	// well over both: the window's first jump.
	if !w.add(usual+pingJump+time.Millisecond, usual) {
		t.Fatal("a real jump was not the window's first")
	}
	// a second jump is counted but not told as the first again.
	if w.add(3*usual, usual) {
		t.Fatal("a second jump was told as the first")
	}
	if w.jumps != 2 {
		t.Fatalf("jumps %d, want 2", w.jumps)
	}
	// with no usual yet, nothing is a jump.
	var fresh pingWatch
	if fresh.add(time.Second, 0) {
		t.Fatal("a sample with no usual was told as a jump")
	}
	if fresh.samples != 1 || fresh.most != time.Second {
		t.Fatalf("the sample was not counted: %+v", fresh)
	}
}

// Catches: a far player's LATENCY figure with up to a tick's wait in it (user report 2026-12-04, "something is causing
// peoples ping to be higher than it should be"). The client times one probe at a time, the first datagram it sends after our
// ack of the last one; the server answered only a datagram whose ack covered our newest, which on a link with a round trip
// over the ticks' interval none does, so every probe waited for the next frame. Here the link is 100 ms long and the server
// sends a frame every 16 ms: the client's datagrams ack ours six behind. The probe (the first whose ack covers our answer to
// the last) must get its ACK at once, and the datagrams between two probes none.
func TestAFarClientsLatencyProbeIsAnsweredAtOnce(t *testing.T) {
	t.Parallel()
	cipher, err := link.NewCipher(bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32))
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{server: &Server{conn: &countConn{}, cfg: Config{Log: logx.New(io.Discard)}}, runner: &runner{}, addr: &net.UDPAddr{},
		cipher: cipher, player: pingPlayer{name: "Far"}, open: true}
	now := time.Unix(1000, 0)
	const behind = 6 // our datagrams on the way: a 100 ms round trip at one frame every 16 ms
	answered, clientSeq := 0, uint32(0)
	var probeAt uint32 // the first of our datagrams the client's next probe can ack: just after our last answer
	for tick := range 120 {
		c.seq++ // the tick's frame
		ack := uint32(max(int(c.seq)-behind, 0))
		clientSeq++
		before := c.seq
		c.received(link.Packet{Seq: clientSeq, Ack: ack, Kind: link.KindFrame}, now.Add(time.Duration(tick)*16*time.Millisecond))
		got := c.seq != before
		want := ack > probeAt
		if got != want {
			t.Fatalf("tick %d: the datagram acking %d (our last answer %d) answered %v, want %v", tick, ack, probeAt, got, want)
		}
		if got {
			answered++
			probeAt = before
		}
	}
	if answered < 10 {
		t.Fatalf("%d probes answered at once in 120 ticks of a 100 ms link, want about one a round trip", answered)
	}
}
