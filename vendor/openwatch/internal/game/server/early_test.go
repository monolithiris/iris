// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package server

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"slices"
	"testing"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/commands"
	"openwatch/internal/game/link"
	"openwatch/internal/logx"
)

// earlyMatch notes what reaches the match, with the tick that runs next.
type earlyMatch struct {
	Match
	r       *runner
	lead    int
	got     []string
	waiting uint32
}

func (m *earlyMatch) CommandLead() int                { return m.lead }
func (m *earlyMatch) CommandsWait(_ Player, f uint32) { m.waiting = f }
func (m *earlyMatch) FrameArrived(_ Player, tick uint32) {
	m.got = append(m.got, fmt.Sprintf("had %d", tick))
}

type earlyPlayer struct {
	Player
	m    *earlyMatch
	last uint32
}

func (*earlyPlayer) Name() string  { return "Early" }
func (*earlyPlayer) Gone() bool    { return false }
func (*earlyPlayer) Spawned() bool { return true }
func (p *earlyPlayer) TakeCommands(input []commands.Command) {
	for _, c := range input {
		if c.Frame > p.last { // a datagram carries the commands before its newest again
			p.last = c.Frame
			p.m.got = append(p.m.got, fmt.Sprintf("%d before %d", c.Frame, p.m.r.tick+1))
		}
	}
}

// earlyClient is a connected game whose datagrams the test hands over, and its match.
func earlyClient(t *testing.T, lead int) (*Client, *earlyMatch) {
	t.Helper()
	cipher, err := link.NewCipher(bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32))
	if err != nil {
		t.Fatal(err)
	}
	r := &runner{tick: 100}
	m := &earlyMatch{r: r, lead: lead}
	s := &Server{conn: &countConn{}, cfg: Config{Log: logx.New(io.Discard)}}
	c := &Client{server: s, runner: r, match: m, open: true, inFlight: map[uint32]*inFlight{}, addr: &net.UDPAddr{}, cipher: cipher}
	c.player = &earlyPlayer{m: m}
	return c, m
}

// commandPacket is a datagram whose newest command is of the frame, with the one before it again.
func commandPacket(seq, ack, frame uint32) link.Packet {
	var body, w bits.Writer
	body.Bits(30, 16) // latency
	body.Bits(0, 8)   // key flags
	body.Bits(2, 8)
	body.Bits(uint64(frame-1), 32)
	body.Bit(false)          // no movement keys
	body.Bits(0, 16+16+24+8) // the view, the buttons, the action
	body.Bits(0, 16)         // the view delay
	body.Bit(false)          // the next frame
	body.Bit(false)          // the same command
	w.Bit(false)             // no messages
	w.Bit(true)              // a command record
	w.Bits(uint64(body.Len()), 32)
	w.Append(&body)
	data, _ := w.Bytes()
	return link.Packet{Seq: seq, Ack: ack, AckBits: 1<<63 - 1, Kind: link.KindFrame, Payload: data}
}

// tick runs the next tick's part of the runner that hands the waiting datagrams over.
func (m *earlyMatch) tick(c *Client) {
	c.takeEarly(m.r.tick+1, false)
	m.r.tick++
}

func wantGot(t *testing.T, m *earlyMatch, want ...string) {
	t.Helper()
	if !slices.Equal(m.got, want) {
		t.Fatalf("the match got %q, want %q", m.got, want)
	}
}

// Catches: a command run when its datagram comes although the clients lead by a frame (issue #682). Datagrams that come a frame
// ahead, on time and two in one tick each run before their own frame's tick, one a tick.
func TestACommandWaitsForItsFramesTick(t *testing.T) {
	c, m := earlyClient(t, 1)
	m.got = nil
	c.received(commandPacket(1, 0, 102), time.Now()) // ahead by one
	if m.waiting != 102 {
		t.Errorf("the match is told frame %d waits, want 102", m.waiting)
	}
	wantGot(t, m)
	m.tick(c) // 101: nothing due but what the datagram of 102 carries, which waits
	c.received(commandPacket(2, 0, 103), time.Now())
	c.received(commandPacket(3, 0, 104), time.Now()) // two in one tick
	m.tick(c)
	m.tick(c)
	m.tick(c)
	if m.waiting != 0 {
		t.Errorf("the match is told frame %d waits, want none", m.waiting)
	}
	c.received(commandPacket(4, 0, 105), time.Now()) // on time: due before the very next tick
	wantGot(t, m, "101 before 102", "102 before 102", "103 before 103", "104 before 104", "105 before 105")
}

// Catches: a datagram that waits telling the match early what it acknowledges: the client had that frame when it sent these commands,
// not the ones before them (Match.FrameArrived).
func TestAWaitingDatagramKeepsItsAcknowledgement(t *testing.T) {
	c, m := earlyClient(t, 1)
	c.received(commandPacket(1, 0, 101), time.Now())
	for seq := uint32(1); seq <= 2; seq++ {
		c.inFlight[seq] = &inFlight{seq: seq, tick: 90 + seq}
		c.flightOrder = append(c.flightOrder, seq)
	}
	m.got = nil
	c.received(commandPacket(2, 2, 102), time.Now())
	c.received(commandPacket(3, 3, 103), time.Now())
	wantGot(t, m)
	m.tick(c)
	m.tick(c)
	wantGot(t, m, "had 91", "102 before 102")
	m.tick(c)
	wantGot(t, m, "had 91", "102 before 102", "had 92", "103 before 103")
}

// Catches: a datagram stuck behind the wait: with no lead none waits, one too far ahead (a clock not steered yet, a tick held back
// by a stall) runs at once with all before it, and so does all that waits when the game leaves the match's rule behind.
func TestADatagramThatMayNotWaitTakesTheOthersAlong(t *testing.T) {
	c, m := earlyClient(t, 0)
	c.received(commandPacket(1, 0, 103), time.Now())
	wantGot(t, m, "102 before 101", "103 before 101")

	c, m = earlyClient(t, 1)
	c.received(commandPacket(1, 0, 103), time.Now())
	wantGot(t, m)
	c.received(commandPacket(2, 0, 120), time.Now())
	wantGot(t, m, "102 before 101", "103 before 101", "119 before 101", "120 before 101")
	if len(c.early) != 0 || m.waiting != 0 {
		t.Fatalf("%d still wait (told %d)", len(c.early), m.waiting)
	}

	c, m = earlyClient(t, 1)
	c.received(commandPacket(1, 0, 103), time.Now())
	m.lead = 0 // the switch was set back
	c.received(commandPacket(2, 0, 104), time.Now())
	wantGot(t, m, "102 before 101", "103 before 101", "104 before 101")
}
