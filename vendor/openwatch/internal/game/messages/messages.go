// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package messages is the JAM message channel at the start of every game link payload.
//
// The channel:
//
//	1 bit: any messages
//	if set: 4 bits reliable count, 4 bits unreliable count; when either is not 0, pad to a byte, then
//	    reliable: u32 seq, u8 protocol index, u8 message index, JAM fields (in seq order)
//	    unreliable: u8 protocol index, u8 message index, JAM fields
//	each message header starts at the next byte; the stream goes on at the bit after the last message's last bit (a
//	message that ends in bools ends inside its last byte, see TailBits).
//
// The client delivers reliable messages strictly in seq order: it parks one that comes early and drops one it
// already had, so a lost reliable message has to be sent again or everything after it waits.
//
// There is no protocol announcement on this link. The index points into a fixed table the client builds in its
// message system; the message id is the protocol's first id plus the message index.
package messages

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"openwatch/internal/bits"
	"openwatch/internal/jamcodec"
)

// MaxPerKind is the most messages of a kind in a packet: the counts are 4 bits.
const MaxPerKind = 15

type protocol struct {
	crc   uint32
	first uint32
	name  string
}

// protocols is the table, in index order: the protocol CRC, its first message id and its name (ClientIn: the server sends,
// ClientOut: the client sends; empty for the two whose name is not known).
var protocols = [...]protocol{
	{0xC77F6403, 20300, "ClientInInstance"},  // 0
	{0xA7FBBD0C, 21600, "ClientOutInstance"}, // 1
	{0x8F89E0DF, 25000, "ClientInCombat"},    // 2
	{0x82A2F991, 27500, "ClientInVoice"},     // 3
	{0x9F0A9F88, 25800, "ClientInStats"},     // 4
	{0xA9385A52, 30700, "ClientOutCheats"},   // 5
	{0x398E145E, 42900, ""},                  // 6
	{0x741EC7B2, 42800, ""},                  // 7
	{0x716AD5D9, 22300, "ClientOutPvP"},      // 8
	{0x145CE2DA, 25700, "ClientOutStats"},    // 9
	{0xCF043764, 42700, "ClientOutSpectate"}, // 10
}

// Protocol is an entry of the protocol table.
type Protocol struct {
	CRC   uint32
	First uint32 // the id of message index 0
	Name  string // ClientIn...: the server sends, ClientOut...: the client sends; empty when not known
}

// Protocols is the protocol table, in index order.
func Protocols() []Protocol {
	out := make([]Protocol, len(protocols))
	for i, p := range protocols {
		out[i] = Protocol{p.crc, p.first, p.name}
	}
	return out
}

// ErrDecode is a message that cannot be read.
var ErrDecode = errors.New("messages: cannot decode")

// Codec reads and writes the messages of the game link.
type Codec struct{ schemas *jamcodec.Schemas }

// New returns a Codec over the game's message schemas.
func New(schemas *jamcodec.Schemas) *Codec { return &Codec{schemas} }

// Load reads game_schemas_174.json from the data folder.
func Load(dataDir string) (*Codec, error) {
	raw, err := os.ReadFile(filepath.Join(dataDir, "game_schemas_174.json"))
	if err != nil {
		return nil, err
	}
	schemas, err := jamcodec.Load(raw)
	if err != nil {
		return nil, err
	}
	return New(schemas), nil
}

// Location says where a message id sits in the protocol table.
type Location struct {
	Index  int    // protocol index
	CRC    uint32 // protocol CRC
	Offset int    // message index
}

// Locate finds the protocol with the highest first id at or below the message id.
func Locate(msgID uint32) (Location, error) {
	best := -1
	for i, p := range protocols {
		if p.first <= msgID && msgID < p.first+256 && (best < 0 || p.first > protocols[best].first) {
			best = i
		}
	}
	if best < 0 {
		return Location{}, fmt.Errorf("messages: message %d is not on the game link", msgID)
	}
	p := protocols[best]
	return Location{best, p.crc, int(msgID - p.first)}, nil
}

// TailBits is how many bits of the last byte of the message's encoding are on the wire (0: all 8). The client reads a message as
// a bit stream and goes on at the bit after its last one (its channel reader counts the bits of each message,
// ), so a message that ends in a run of bools is shorter than its padded bytes: the ELIMINATED notice 25005
// {u64, entity, entity, u8, bool} is 137 bits, not 144. Written padded, everything after it in the datagram was read 7 bits
// late, the killer's script chunk among it, and the killer's ultimate charge, cooldowns and reload stopped until the next body.
func (c *Codec) TailBits(msgID uint32) int {
	loc, err := Locate(msgID)
	if err != nil {
		return 0
	}
	n, err := c.schemas.TailBits(loc.CRC, msgID)
	if err != nil {
		return 0
	}
	return n
}

// TailBitsOf is TailBits from an encoded message (Encode's bytes): it sees the bools an array at the end holds, which
// the schema alone cannot tell, so it is the one to send with. A message that cannot be read gives 0.
func (c *Codec) TailBitsOf(encoded []byte) int {
	_, _, end, err := c.readMessageBits(encoded, 0)
	if err != nil {
		return 0
	}
	return end & 7
}

// Encode is the protocol index, the message index and the message's fields.
func (c *Codec) Encode(msgID uint32, value jamcodec.Message) ([]byte, error) {
	loc, err := Locate(msgID)
	if err != nil {
		return nil, err
	}
	body, err := c.schemas.Encode(loc.CRC, msgID, value)
	if err != nil {
		return nil, err
	}
	return append([]byte{byte(loc.Index), byte(loc.Offset)}, body...), nil
}

// Reliable is a reliable message ready to send: its sequence number and its encoding. TailBits is how many bits of the
// last byte of Message are written (0: all 8), see tailBits.
type Reliable struct {
	Seq      uint32
	Message  []byte
	TailBits int
}

// WriteChannel writes the message channel. The messages are written into the frame itself, because their padding
// is to a byte of the payload. Each message header starts at the next byte;
// after the final message, the next channel starts at its final bit.
func WriteChannel(w *bits.Writer, reliable []Reliable, unreliable [][]byte) error {
	if len(reliable) == 0 && len(unreliable) == 0 {
		w.Bit(false)
		return nil
	}
	if len(reliable) > MaxPerKind || len(unreliable) > MaxPerKind {
		return fmt.Errorf("messages: at most %d messages of a kind per packet", MaxPerKind)
	}
	w.Bit(true)
	w.Bits(uint64(len(reliable)), 4)
	w.Bits(uint64(len(unreliable)), 4)
	w.Align()
	for _, m := range reliable {
		w.Align()
		var seq [4]byte
		binary.LittleEndian.PutUint32(seq[:], m.Seq)
		w.Raw(seq[:])
		if m.TailBits > 0 && m.TailBits < 8 && len(m.Message) > 0 {
			last := len(m.Message) - 1
			w.Raw(m.Message[:last])
			w.Bits(uint64(m.Message[last])&(1<<m.TailBits-1), m.TailBits)
		} else {
			w.Raw(m.Message)
		}
	}
	for _, m := range unreliable {
		w.Align()
		w.Raw(m)
	}
	return nil
}

// ReliableIn is a reliable message the client sent. Raw is its bytes after the sequence number, a slice of the payload:
// ReadMessage reads them again.
type ReliableIn struct {
	Seq   uint32
	ID    uint32
	Value jamcodec.Message
	Raw   []byte
}

// UnreliableIn is an unreliable message the client sent.
type UnreliableIn struct {
	ID    uint32
	Value jamcodec.Message
}

// ReadChannel reads the reliable and unreliable messages. The reader is left where the next channel starts: at the bit
// after the last message's last one, as the client's writer puts it, mirroring WriteChannel. A message
// ending in bools (21604 hero options {list, bool, bool}: 34 bits) ends inside its last byte; read to the byte, the
// input record after it was read 6 bits late and refused (autotest 20261030-200323: "the record says 1140850690 bits").
// With both counts 0 there is no padding: the client's input record then starts at bit 9.
func (c *Codec) ReadChannel(r *bits.Reader) ([]ReliableIn, []UnreliableIn, error) {
	if !r.Bit() {
		return nil, nil, r.Err()
	}
	nReliable, nUnreliable := int(r.Bits(4)), int(r.Bits(4))
	if nReliable == 0 && nUnreliable == 0 {
		return nil, nil, r.Err()
	}
	r.Align()
	if r.Err() != nil {
		return nil, nil, r.Err()
	}
	data, pos := r.Data(), r.Pos()>>3
	endBit := pos * 8
	var reliable []ReliableIn
	var unreliable []UnreliableIn
	for i := 0; i < nReliable; i++ {
		if pos+4 > len(data) {
			return nil, nil, fmt.Errorf("%w: reliable header past the end", ErrDecode)
		}
		seq := binary.LittleEndian.Uint32(data[pos:])
		id, value, bit, err := c.readMessageBits(data, pos+4)
		if err != nil {
			return nil, nil, err
		}
		end := (bit + 7) >> 3
		reliable = append(reliable, ReliableIn{seq, id, value, data[pos+4 : end]})
		pos, endBit = end, bit
	}
	for i := 0; i < nUnreliable; i++ {
		id, value, bit, err := c.readMessageBits(data, pos)
		if err != nil {
			return nil, nil, err
		}
		unreliable = append(unreliable, UnreliableIn{id, value})
		pos, endBit = (bit+7)>>3, bit
	}
	r.Seek(endBit)
	return reliable, unreliable, nil
}

// ReadMessage reads one message from its bytes: the protocol index, the message index and the fields.
func (c *Codec) ReadMessage(raw []byte) (uint32, jamcodec.Message, error) {
	id, value, _, err := c.readMessage(raw, 0)
	return id, value, err
}

// ReadMessageAt reads the message (protocol index, offset, fields) that starts at byte pos of data and returns the byte after
// its fields: the reel's channel 0 parts hold messages back to back with no sequence (reel.Notice).
func (c *Codec) ReadMessageAt(data []byte, pos int) (uint32, jamcodec.Message, int, error) {
	return c.readMessage(data, pos)
}

// readMessageBits is readMessage with the end as a bit position (jamcodec.Schemas.ReadBits).
func (c *Codec) readMessageBits(data []byte, pos int) (uint32, jamcodec.Message, int, error) {
	if pos+2 > len(data) {
		return 0, nil, 0, fmt.Errorf("%w: message header past the end", ErrDecode)
	}
	index, offset := int(data[pos]), uint32(data[pos+1])
	if index >= len(protocols) {
		return 0, nil, 0, fmt.Errorf("%w: unknown protocol index %d", ErrDecode, index)
	}
	p := protocols[index]
	id := p.first + offset
	value, end, err := c.schemas.ReadBits(p.crc, id, data, pos+2)
	if err != nil {
		return 0, nil, 0, fmt.Errorf("%w: %v", ErrDecode, err)
	}
	return id, value, end, nil
}

func (c *Codec) readMessage(data []byte, pos int) (uint32, jamcodec.Message, int, error) {
	if pos+2 > len(data) {
		return 0, nil, 0, fmt.Errorf("%w: message header past the end", ErrDecode)
	}
	index, offset := int(data[pos]), uint32(data[pos+1])
	if index >= len(protocols) {
		return 0, nil, 0, fmt.Errorf("%w: unknown protocol index %d", ErrDecode, index)
	}
	p := protocols[index]
	id := p.first + offset
	value, end, err := c.schemas.Read(p.crc, id, data, pos+2)
	if err != nil {
		return 0, nil, 0, fmt.Errorf("%w: %v", ErrDecode, err)
	}
	return id, value, end, nil
}

// Empty is a message with every field at its default, useful as a template.
func (c *Codec) Empty(msgID uint32) (jamcodec.Message, error) {
	loc, err := Locate(msgID)
	if err != nil {
		return nil, err
	}
	return c.schemas.Empty(loc.CRC, msgID)
}
