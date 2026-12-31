// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"fmt"
	"net"
	"sort"
	"testing"
	"time"

	"openwatch/internal/bits"
	"openwatch/internal/game/link"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/reel"
	"openwatch/internal/game/world"
	"openwatch/internal/gamehost"
	"openwatch/internal/jamcodec"
)

// View is what a game has been told, as its client keeps it: the reliable messages in their order, and each entity as the
// frames left it.
type View struct {
	codec *messages.Codec
	// Tick is the packet frame of the newest world frame.
	Tick uint32
	// Frames counts the world frames taken.
	Frames int
	// Told are the server's reliable messages, each once, in their order.
	Told []Told
	told map[uint32]bool
	// World is every entity the frames named, by id.
	World map[uint32]*Seen
	// Strays are the blocks that named an entity the client did not have, or created one it had, in the words of the log.
	Strays []string

	rings moveRings
}

// Told is one reliable message of the server: its id, its fields and the packet frame that brought it.
type Told struct {
	ID    uint32
	Value jamcodec.Message
	Tick  uint32
}

// Seen is an entity as the client has it.
type Seen struct {
	ID      uint32
	Creates int  // creates taken
	Alive   bool // created, not destroyed since
	// Create is the latest create, Components its components with every update since.
	Create     *Create
	Components Components
	// Records counts the movement records; Last is the newest and LastTick the packet frame it came in.
	Records  int
	Last     *Moved
	LastTick uint32
	// Chunks are the statescript chunks since the latest create, Shots the shot records of its projectile channel, States
	// its projectile states.
	Chunks []*Chunk
	Shots  []Shot
	States []*ProjectileState
	// Updates counts the updates taken.
	Updates int
}

// Filter is the entity's filter word (component 26), false when the client has none.
func (s *Seen) Filter() (uint64, bool) { return s.Components.Uint(26, 0) }

// NewView is a game that has been told nothing yet.
func NewView(codec *messages.Codec) *View {
	return &View{codec: codec, told: map[uint32]bool{}, World: map[uint32]*Seen{}, rings: moveRings{}}
}

// Take reads a world frame's payload and applies it: the reliable messages it has not had, then each entity block as the
// client takes it.
func (v *View) Take(payload []byte) (*WorldFrame, error) {
	f, err := readWorldFrame(payload, v.codec, v.rings)
	if err != nil {
		return nil, err
	}
	v.Frames++
	v.Tick = f.Tick
	for _, m := range f.Reliable {
		if v.told[m.Seq] {
			continue
		}
		v.told[m.Seq] = true
		v.Told = append(v.Told, Told{ID: m.ID, Value: m.Value, Tick: f.Tick})
	}
	for _, e := range f.Entities {
		v.apply(f.Tick, e)
	}
	return f, nil
}

// apply takes one entity block as the client takes it: the create or the destroy, the chunk, the projectile channel, the
// movement record and the update.
func (v *View) apply(tick uint32, e EntityBlock) {
	s := v.World[e.Entity]
	if s == nil {
		s = &Seen{ID: e.Entity}
		v.World[e.Entity] = s
	}
	switch e.Op {
	case world.OpCreate:
		if s.Alive {
			v.stray(tick, e.Entity, "a create of an entity it has")
		}
		s.Creates++
		s.Alive, s.Create, s.Components, s.Chunks = true, e.Create, Components{}, nil
		for index, fields := range e.Create.Components {
			s.Components[index] = fields
		}
		if e.Create.Movement != nil {
			m := *e.Create.Movement
			s.Last, s.LastTick = &m, tick
		}
	case world.OpDestroy:
		if !s.Alive {
			v.stray(tick, e.Entity, "a destroy of an entity it does not have")
		}
		s.Alive = false
		return
	}
	if !s.Alive && (e.Chunk != nil || e.Ch2 != nil || e.Movement != nil || e.Op == world.OpUpdate) {
		v.stray(tick, e.Entity, "a block for an entity it does not have")
		return
	}
	if e.Chunk != nil {
		s.Chunks = append(s.Chunks, e.Chunk)
	}
	if e.Ch2 != nil {
		s.Shots = append(s.Shots, e.Ch2.Shots...)
		if e.Ch2.State != nil {
			s.States = append(s.States, e.Ch2.State)
		}
	}
	if e.Movement != nil {
		s.Records++
		m := *e.Movement
		s.Last, s.LastTick = &m, tick
	}
	if e.Op == world.OpUpdate {
		s.Updates++
		for index, fields := range e.Update {
			merged := map[int]any{}
			for k, value := range s.Components[index] {
				merged[k] = value
			}
			for k, value := range fields {
				merged[k] = value
			}
			s.Components[index] = merged
		}
	}
}

func (v *View) stray(tick uint32, entity uint32, what string) {
	v.Strays = append(v.Strays, fmt.Sprintf("frame %d: %s (%08X)", tick, what, entity))
}

// Has reports whether the client has the entity now.
func (v *View) Has(entity uint32) bool {
	s := v.World[entity]
	return s != nil && s.Alive
}

// ToldIDs are the ids of the reliable messages told, in order.
func (v *View) ToldIDs() []uint32 {
	out := make([]uint32, len(v.Told))
	for i, m := range v.Told {
		out[i] = m.ID
	}
	return out
}

// Messages are the reliable messages of one id, in order.
func (v *View) Messages(id uint32) []Told {
	var out []Told
	for _, m := range v.Told {
		if m.ID == id {
			out = append(out, m)
		}
	}
	return out
}

// Alive are the entities the client has now, in id order.
func (v *View) Alive() []uint32 {
	var out []uint32
	for id, s := range v.World {
		if s.Alive {
			out = append(out, id)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Client is a game that keeps its side of the link as the client does, as far as a match needs it: every datagram it
// sends acknowledges the ones it got (its ack and ack bits), it sends each of its reliable messages once, and once it is in
// the world it sends a command record in every datagram. It reads every world frame whole and keeps what it was told (View).
type Client struct {
	*View
	t      testing.TB
	Name   string
	conn   *net.UDPConn
	cipher *link.Cipher
	id     uint32
	seq    uint32
	window link.ReceiveWindow
	// reliable is the sequence number of the client's next reliable message, waiting its messages for the next datagram.
	reliable uint32
	waiting  []messages.Reliable
	// Pieces are the replay piece bodies taken (datagrams of header nibble 15, reel.ParsePiece), as they came.
	Pieces [][]byte

	// Command is what the next command records say.
	Command Command
	frame   uint32
	sending bool
}

// Command is a command frame's input as the client's command record carries it.
type Command struct {
	Forward, Right int // throttles, -127 to 127
	Yaw, Pitch     int // s16 angle units
	Buttons        int
}

// NewClient opens a game with the keys of a handoff, talking to the server's UDP port.
func NewClient(t testing.TB, name string, codec *messages.Codec, port int, h gamehost.Handoff) *Client {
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
	return &Client{View: NewView(codec), t: t, Name: name, conn: conn, cipher: cipher, id: uint32(h.Conn)}
}

// send seals and sends a datagram that acknowledges what the client got.
func (c *Client) send(flags, kind uint8, payload []byte) {
	c.t.Helper()
	p := link.Packet{Conn: c.id, Kind: kind, Seq: c.seq, Ack: c.window.Expected, AckBits: c.window.Bits, Flags: flags, Payload: payload}
	c.seq++
	datagram, err := c.cipher.Seal(p)
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := c.conn.Write(datagram); err != nil {
		c.t.Fatal(err)
	}
}

// Connect does the handshake: SYN, SYN|ACK, ACK.
func (c *Client) Connect() {
	c.t.Helper()
	c.send(link.SYN, link.KindControl, nil)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		p, ok := c.receive(200 * time.Millisecond)
		if ok && p.Flags&(link.SYN|link.ACK) == link.SYN|link.ACK {
			c.send(link.ACK, link.KindControl, nil)
			return
		}
	}
	c.t.Fatalf("%s: no SYN|ACK", c.Name)
}

// receive reads one datagram the client can open, and counts it in the window.
func (c *Client) receive(wait time.Duration) (link.Packet, bool) {
	c.conn.SetReadDeadline(time.Now().Add(wait))
	buf := make([]byte, 4096)
	n, err := c.conn.Read(buf)
	if err != nil {
		return link.Packet{}, false
	}
	p, ok := c.cipher.Open(buf[:n])
	if !ok {
		return link.Packet{}, false
	}
	c.window.Accept(p.Seq)
	return p, true
}

// Queue puts a reliable message in the client's next datagram.
func (c *Client) Queue(id uint32, value jamcodec.Message) {
	c.t.Helper()
	encoded, err := c.codec.Encode(id, value)
	if err != nil {
		c.t.Fatal(err)
	}
	c.waiting = append(c.waiting, messages.Reliable{Seq: c.reliable, Message: encoded, TailBits: c.codec.TailBitsOf(encoded)})
	c.reliable++
}

// SendCommands makes every datagram from now on carry a command record, or none (the client sends them once it is in the
// world).
func (c *Client) SendCommands(on bool) { c.sending = on }

// Pump takes what the server sent since the last pump and answers it with one datagram: the waiting reliable messages, the
// command record and the acknowledgement of everything taken.
func (c *Client) Pump() {
	c.t.Helper()
	for {
		p, ok := c.receive(time.Millisecond)
		if !ok {
			break
		}
		if p.Kind == link.KindFrame && len(p.Payload) > 0 {
			if _, err := c.Take(p.Payload); err != nil {
				c.t.Fatalf("%s: %v", c.Name, err)
			}
		}
		if p.Kind == reel.Nibble {
			c.Pieces = append(c.Pieces, p.Payload)
		}
	}
	w := &bits.Writer{}
	n := min(len(c.waiting), messages.MaxPerKind)
	if err := messages.WriteChannel(w, c.waiting[:n], nil); err != nil {
		c.t.Fatal(err)
	}
	c.waiting = c.waiting[n:]
	if c.sending && c.Tick > 0 {
		c.frame = max(c.frame+1, c.Tick+1)
		WriteCommand(w, c.frame, c.Command)
	}
	data, err := w.Bytes()
	if err != nil {
		c.t.Fatal(err)
	}
	c.send(link.ACK, link.KindFrame, data)
}

// Entry is a command of a record: the frame it is for and its input.
type Entry struct {
	Frame uint32
	In    Command
}

// WriteCommand writes the command record of a single command.
func WriteCommand(w *bits.Writer, frame uint32, in Command) { WriteCommands(w, []Entry{{frame, in}}) }

// WriteCommands writes a command record as the client does (commands.Read reads it): the commands oldest first, the first whole, each other
// as its difference from the one before. A step of more than one frame between two says the client never ran the frames in it. There must
// be a command.
func WriteCommands(w *bits.Writer, entries []Entry) {
	var body bits.Writer
	body.Bits(30, 16) // latency, ms
	body.Bits(0, 8)   // key flags
	first := entries[0].In
	body.Bits(uint64(len(entries)), 8)
	body.Bits(uint64(entries[0].Frame), 32)
	if first.Forward == 0 && first.Right == 0 {
		body.Bit(false)
	} else {
		body.Bit(true)
		body.Bit(false) // not the compact form
		body.Bit(first.Right != 0)
		if first.Right != 0 {
			body.Signed(int64(first.Right), 8)
		}
		body.Bit(first.Forward != 0)
		if first.Forward != 0 {
			body.Signed(int64(first.Forward), 8)
		}
	}
	body.Signed(int64(first.Yaw), 16)
	body.Signed(int64(first.Pitch), 16)
	body.Bits(wireButtons(first.Buttons), 24)
	body.Bits(0, 8)  // action
	body.Bits(0, 16) // the view delay
	for i := 1; i < len(entries); i++ {
		writeStep(&body, entries[i].Frame-entries[i-1].Frame)
		writeChange(&body, entries[i-1].In, entries[i].In)
	}
	w.Bit(true)
	w.Bits(uint64(body.Len()), 32)
	w.Append(&body)
}

// Close sends FIN: the game leaves.
func (c *Client) Close() { c.send(link.FIN|link.ACK, link.KindControl, nil) }

// wireButtons are the buttons as a command record carries them, without the bit of a click inside a frame.
func wireButtons(buttons int) uint64 { return uint64(buttons) & 0xFFFFFF &^ 0x10000 }

// writeStep writes how many frames a command is after the one before.
func writeStep(body *bits.Writer, step uint32) {
	if step == 1 {
		body.Bit(false)
		return
	}
	body.Bit(true)
	switch {
	case step < 4:
		body.Bit(true)
		body.Bits(uint64(step), 2)
	case step < 64:
		body.Bit(false)
		body.Bit(true)
		body.Bits(uint64(step), 6)
	default:
		body.Bits(0, 2)
		body.Bits(uint64(step), 32)
	}
}

// writeChange writes a command as its difference from the one before: a 0 bit when they are the same.
func writeChange(body *bits.Writer, was, in Command) {
	body.Bit(in != was)
	if in == was {
		return
	}
	moved := in.Forward != was.Forward || in.Right != was.Right
	body.Bit(moved)
	if moved {
		body.Bit(false) // not the compact form
		for _, axis := range [2][2]int{{was.Right, in.Right}, {was.Forward, in.Forward}} {
			body.Bit(axis[0] != axis[1])
			if axis[0] != axis[1] {
				body.Signed(int64(axis[1]), 8)
			}
		}
	}
	for _, turned := range [2]int16{int16(in.Pitch) - int16(was.Pitch), int16(in.Yaw) - int16(was.Yaw)} {
		body.Bit(turned != 0)
		if turned != 0 {
			body.Bits(0, 2) // neither the 8-bit nor the 10-bit form
			body.Signed(int64(turned), 16)
		}
	}
	body.Bit(false) // the view delay did not change
	body.Bit(in.Buttons != was.Buttons)
	if in.Buttons != was.Buttons {
		body.Bits(wireButtons(in.Buttons), 24)
	}
	body.Bit(false) // no action
}
