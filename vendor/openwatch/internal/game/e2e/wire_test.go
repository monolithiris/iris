// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package e2e

import (
	"fmt"
	"net"
	"sync"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/link"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/server/servertest"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// The wire between the detached server and the simulated games: no socket and no goroutine, so that a run is the same on every
// machine.

// commandWindow is how many commands a record carries: the client repeats those the server has not acknowledged.
const commandWindow = 4

// sent is one datagram the server wrote.
type sent struct {
	to   string // the addressee, as its address prints
	tick int
	data []byte
}

// wireNet is the server's packet connection: each write lands in the inbox of its address.
type wireNet struct {
	mu    sync.Mutex
	tick  int // the run's tick, which the log entries carry
	inbox map[string][][]byte
	log   []sent
}

var _ net.PacketConn = (*wireNet)(nil)

func newWireNet() *wireNet { return &wireNet{inbox: map[string][][]byte{}} }

// WriteTo implements net.PacketConn. The server uses its buffer again, so the bytes are copied.
func (n *wireNet) WriteTo(data []byte, to net.Addr) (int, error) {
	datagram, address := append([]byte(nil), data...), to.String()
	n.mu.Lock()
	defer n.mu.Unlock()
	n.inbox[address] = append(n.inbox[address], datagram)
	n.log = append(n.log, sent{to: address, tick: n.tick, data: datagram})
	return len(data), nil
}

// take empties an address's inbox.
func (n *wireNet) take(address string) [][]byte {
	n.mu.Lock()
	defer n.mu.Unlock()
	datagrams := n.inbox[address]
	delete(n.inbox, address)
	return datagrams
}

// ReadFrom implements net.PacketConn. The run hands the server its datagrams itself (Server.HandleDatagram).
func (n *wireNet) ReadFrom([]byte) (int, net.Addr, error) { return 0, nil, net.ErrClosed }

func (n *wireNet) LocalAddr() net.Addr { return &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 3730} }

func (n *wireNet) Close() error                     { return nil }
func (n *wireNet) SetDeadline(time.Time) error      { return nil }
func (n *wireNet) SetReadDeadline(time.Time) error  { return nil }
func (n *wireNet) SetWriteDeadline(time.Time) error { return nil }

// takenFrame is one world frame a game took.
type takenFrame struct {
	tick  int
	frame *servertest.WorldFrame
	size  int // the payload's bytes
}

// game is one simulated client: its side of the link, what it was told (View) and what it does.
type game struct {
	*servertest.View
	name    string
	account uint64
	addr    *net.UDPAddr
	cipher  *link.Cipher
	id, seq uint32 // the connection, and the next datagram's number
	window  link.ReceiveWindow
	codec   *messages.Codec

	reliable uint32              // the number of the next reliable message
	waiting  []messages.Reliable // for the next datagrams

	frame   uint32 // the newest command's
	sending bool   // it sends commands: it is in the world
	command servertest.Command
	press   []int              // the buttons to press, one entry a command
	sent    []servertest.Entry // every command
	ran     map[uint32]bool    // the frames of its commands
	skip    uint32             // how many frames the next command leaves out

	pings      []pingSent
	left       bool // it sent its FIN
	frames     []takenFrame
	unreadable []string // what it could not open or read
	opened     int      // datagrams that did open
}

// newGame is the game of a handoff's player at a loopback port.
func newGame(name string, account uint64, port int, codec *messages.Codec, h gamehost.Handoff) (*game, error) {
	// the handoff names its keys from the server's side: what goes out there comes in here
	cipher, err := link.NewCipher(h.KeyOut[:], h.KeyIn[:])
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return &game{
		View: servertest.NewView(codec), name: name, account: account, addr: &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port},
		cipher: cipher, id: uint32(h.Conn), codec: codec, ran: map[uint32]bool{},
	}, nil
}

// datagram seals the game's next packet, which acknowledges everything it took.
func (g *game) datagram(flags, kind uint8, payload []byte) ([]byte, error) {
	p := link.Packet{Conn: g.id, Kind: kind, Seq: g.seq, Ack: g.window.Expected, AckBits: g.window.Bits, Flags: flags, Payload: payload}
	g.seq++
	return g.cipher.Seal(p)
}

// queue adds a reliable message to the ones waiting for a datagram (answer), each sent once.
func (g *game) queue(id uint32, value jamcodec.Message) error {
	encoded, err := g.codec.Encode(id, value)
	if err != nil {
		return fmt.Errorf("%s: message %d: %w", g.name, id, err)
	}
	g.waiting = append(g.waiting, messages.Reliable{Seq: g.reliable, Message: encoded, TailBits: g.codec.TailBitsOf(encoded)})
	g.reliable++
	return nil
}

// take reads what the server sent the game since the last take.
func (g *game) take(n *wireNet, tick int) {
	for _, data := range n.take(g.addr.String()) {
		p, ok := g.cipher.Open(data)
		if !ok {
			g.unreadable = append(g.unreadable, fmt.Sprintf("tick %d: a datagram of %d bytes does not open", tick, len(data)))
			continue
		}
		g.opened++
		g.window.Accept(p.Seq)
		if p.Kind != link.KindFrame || len(p.Payload) == 0 {
			continue
		}
		frame, err := g.Take(p.Payload)
		if err != nil {
			g.unreadable = append(g.unreadable, fmt.Sprintf("tick %d, packet %d: %v", tick, p.Seq, err))
			continue
		}
		g.frames = append(g.frames, takenFrame{tick: tick, frame: frame, size: len(p.Payload)})
	}
}

// answer is the game's datagram for this tick: the waiting reliable messages, then its commands.
func (g *game) answer() ([]byte, error) {
	w := &bits.Writer{}
	n := min(len(g.waiting), messages.MaxPerKind)
	if err := messages.WriteChannel(w, g.waiting[:n], nil); err != nil {
		return nil, fmt.Errorf("%s: %w", g.name, err)
	}
	g.waiting = g.waiting[n:]
	if g.sending && g.Tick > 0 {
		g.nextCommand()
		servertest.WriteCommands(w, g.sent[max(0, len(g.sent)-commandWindow):])
	}
	payload, err := w.Bytes()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", g.name, err)
	}
	return g.datagram(link.ACK, link.KindFrame, payload)
}

// nextCommand plays the game's next command frame, which stays ahead of the newest frame it was sent.
func (g *game) nextCommand() {
	g.frame = max(g.frame+1+g.skip, g.Tick+1)
	g.skip = 0
	in := g.command
	if len(g.press) > 0 {
		in.Buttons |= g.press[0]
		g.press = g.press[1:]
	}
	g.sent = append(g.sent, servertest.Entry{Frame: g.frame, In: in})
	if g.ran == nil { // a load run forgets them (loadGame.forget)
		g.ran = map[uint32]bool{}
	}
	g.ran[g.frame] = true
}

// hitch makes the game's clock jump: the client numbers its commands by a clock that a packet frame ahead of it moves on, and the
// frames in between are never run.
func (g *game) hitch(frames uint32) { g.skip = frames }
