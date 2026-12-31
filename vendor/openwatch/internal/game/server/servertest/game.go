// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"net"
	"testing"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/link"
	"openwatch/internal/game/messages"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// Game plays the client's side of the game link, as far as the tests need it.
type Game struct {
	t        *testing.T
	conn     *net.UDPConn
	cipher   *link.Cipher
	id       uint32
	seq      uint32
	expected uint32
	reliable uint32
	codec    *messages.Codec
}

// NewGame opens a pretend game with the keys of a handoff, talking to the server's UDP port.
func NewGame(t *testing.T, codec *messages.Codec, port int, h gamehost.Handoff) *Game {
	t.Helper()
	conn, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	cipher, err := link.NewCipher(h.KeyOut[:], h.KeyIn[:])
	if err != nil {
		t.Fatal(err)
	}
	return &Game{t: t, conn: conn, cipher: cipher, id: uint32(h.Conn), codec: codec}
}

// Send sends a datagram.
func (g *Game) Send(flags uint8, kind uint8, payload []byte) {
	g.t.Helper()
	p := link.Packet{Conn: g.id, Kind: kind, Seq: g.seq, Ack: g.expected, AckBits: 1, Flags: flags, Payload: payload}
	g.seq++
	datagram, err := g.cipher.Seal(p)
	if err != nil {
		g.t.Fatal(err)
	}
	if _, err := g.conn.Write(datagram); err != nil {
		g.t.Fatal(err)
	}
}

// SendMessage sends one reliable message.
func (g *Game) SendMessage(id uint32, value jamcodec.Message) {
	g.t.Helper()
	encoded, err := g.codec.Encode(id, value)
	if err != nil {
		g.t.Fatal(err)
	}
	w := &bits.Writer{}
	if err := messages.WriteChannel(w, []messages.Reliable{{Seq: g.reliable, Message: encoded}}, nil); err != nil {
		g.t.Fatal(err)
	}
	g.reliable++
	data, _ := w.Bytes()
	g.Send(link.ACK, link.KindFrame, data)
}

// Receive reads one datagram.
func (g *Game) Receive(wait time.Duration) (link.Packet, bool) {
	g.conn.SetReadDeadline(time.Now().Add(wait))
	buf := make([]byte, 4096)
	n, err := g.conn.Read(buf)
	if err != nil {
		return link.Packet{}, false
	}
	p, ok := g.cipher.Open(buf[:n])
	if ok {
		g.expected = p.Seq + 1
	}
	return p, ok
}

// Frame is what one world frame carried: the reliable message ids and the number of entities.
type Frame struct {
	IDs      []uint32
	Entities int
}

// FramesUntil reads frames until wanted says so, and returns what it saw. A frame's entities are counted after its
// messages, which may end inside a byte, and after the bytes of the breakable field it carries.
func (g *Game) FramesUntil(wanted func(Frame) bool, wait time.Duration) []Frame {
	g.t.Helper()
	var seen []Frame
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		p, ok := g.Receive(200 * time.Millisecond)
		if !ok || p.Kind != link.KindFrame {
			continue
		}
		head, count, err := readHead(bits.NewReader(p.Payload), g.codec)
		if err != nil {
			g.t.Fatalf("a frame the client cannot read: %v", err)
		}
		f := Frame{Entities: count}
		for _, m := range head.Reliable {
			f.IDs = append(f.IDs, m.ID)
		}
		seen = append(seen, f)
		if wanted(f) {
			return seen
		}
	}
	g.t.Fatalf("not seen in time: %v", seen)
	return nil
}

// IDsUntil reads frames until one carries the reliable message, and returns every reliable id it saw.
func (g *Game) IDsUntil(id uint32, wait time.Duration) []uint32 {
	g.t.Helper()
	var ids []uint32
	g.FramesUntil(func(f Frame) bool {
		for _, got := range f.IDs {
			ids = append(ids, got)
			if got == id {
				return true
			}
		}
		return false
	}, wait)
	return ids
}

// Connect does the handshake: SYN, SYN|ACK, ACK.
func (g *Game) Connect() {
	g.t.Helper()
	g.Send(link.SYN, link.KindControl, nil)
	answer, ok := g.Receive(2 * time.Second)
	if !ok || answer.Flags&(link.SYN|link.ACK) != link.SYN|link.ACK {
		g.t.Fatalf("no SYN|ACK: %+v %v", answer, ok)
	}
	g.Send(link.ACK, link.KindControl, nil)
}

// Silent reports whether the server sends nothing for a while.
func (g *Game) Silent(wait time.Duration) bool {
	_, ok := g.Receive(wait)
	return !ok
}

// Close sends FIN.
func (g *Game) Close() { g.Send(link.FIN|link.ACK, link.KindControl, nil) }
