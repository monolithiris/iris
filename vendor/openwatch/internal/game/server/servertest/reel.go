// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"

	"openwatch/internal/bits"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
	"openwatch/internal/jamcodec"
)

// Reel is a reel file ("prp") as the stock client reads it (docs/DESIGN.md "Replays"; reel.Write is the writer).
type Reel struct {
	Map, Mode, Mission uint64
	Quanta             uint32
	LengthMS           uint32
	Flags              byte
	// Section is the reel-header section's fields after its empty array: ms, first tick, last tick, first frame, last frame, e.
	SectionMS                uint64
	FirstTick, LastTick      uint64
	FirstFrame, LastFrame, E int32
	Frames                   []ReelFrame
}

// ReelFrame is one frame record: the 20-byte header and the entity records of its payload.
type ReelFrame struct {
	Snapshot bool
	Number   uint32
	Tick     uint32
	Step     float32
	Records  []EntityBlock
	// Breaks are the bytes of the breakable field in the frame's queue 5.
	Breaks []world.BreakByte
}

// ErrReel is the error of a reel the client refuses; the client's own error numbers are named in the message.
var ErrReel = errors.New("servertest: a reel the client refuses")

// ReadReel reads a reel as the client does: the file header, the flag-0x02
// section, each frame record (: payload <= 0x40000-20, step in 0..86400,
// frame numbers never going back) and each payload as walks it.
func ReadReel(data []byte) (*Reel, error) { return ReadReelWith(data, nil) }

// ReadReelWith is ReadReel that also reads channel 0's entity parts with codec (nil: a reel with messages is an error): each
// record's messages are its EntityBlock.Messages.
func ReadReelWith(data []byte, codec *messages.Codec) (*Reel, error) {
	le := binary.LittleEndian
	if len(data) < 0xa9 {
		return nil, fmt.Errorf("%w: a file header of %d bytes", ErrReel, len(data))
	}
	if string(data[:3]) != "prp" {
		return nil, fmt.Errorf("%w: error 2, bad magic", ErrReel)
	}
	if data[3] != 9 {
		return nil, fmt.Errorf("%w: error 3, version %d", ErrReel, data[3])
	}
	r := &Reel{Map: le.Uint64(data[8:]), Mode: le.Uint64(data[0x10:]), Mission: le.Uint64(data[0x18:]),
		Quanta: le.Uint32(data[0x20:]), LengthMS: le.Uint32(data[0x24:]), Flags: data[0x48]}
	if r.Quanta < 1 || r.Quanta > 1000 {
		return nil, fmt.Errorf("%w: error 15, +0x20 = %d", ErrReel, r.Quanta)
	}
	if r.Flags&^0x03 != 0 {
		return nil, fmt.Errorf("%w: flags %#x (only the section and a zlib body are read here)", ErrReel, r.Flags)
	}
	rest := data[0xa9:]
	if r.Flags&0x02 != 0 {
		if len(rest) < 4 {
			return nil, fmt.Errorf("%w: no section size", ErrReel)
		}
		size := le.Uint32(rest)
		if size > 0x800 || int(size) > len(rest)-4 || size < 0x28 {
			return nil, fmt.Errorf("%w: a section of %d bytes", ErrReel, size)
		}
		s := rest[4 : 4+size]
		if le.Uint32(s) != 0 {
			return nil, fmt.Errorf("%w: a section with %d array entries", ErrReel, le.Uint32(s))
		}
		r.SectionMS, r.FirstTick, r.LastTick = le.Uint64(s[4:]), le.Uint64(s[12:]), le.Uint64(s[20:])
		r.FirstFrame, r.LastFrame, r.E = int32(le.Uint32(s[28:])), int32(le.Uint32(s[32:])), int32(le.Uint32(s[36:]))
		if r.LastTick < r.FirstTick {
			return nil, fmt.Errorf("%w: error 17", ErrReel)
		}
		if r.LastFrame < r.FirstFrame {
			return nil, fmt.Errorf("%w: error 18", ErrReel)
		}
		rest = rest[4+size:]
	}
	if r.Flags&0x01 != 0 {
		// flag bit 0 without bit 3: the rest is one zlib (or gzip) stream the client inflates before it reads a frame (
		// : windowBits 15 + 32), with its checksum checked. Bytes after the stream's end are ignored here; what the
		// client does with them is not read. reel.Compress is the writer.
		z, err := zlib.NewReader(bytes.NewReader(rest))
		if err != nil {
			return nil, fmt.Errorf("%w: the compressed frames: %v", ErrReel, err)
		}
		if rest, err = io.ReadAll(z); err != nil {
			return nil, fmt.Errorf("%w: the compressed frames: %v", ErrReel, err)
		}
	}
	var lowest uint32
	for len(rest) > 0 {
		if len(rest) < 20 {
			return nil, fmt.Errorf("%w: %d bytes after the last frame", ErrReel, len(rest))
		}
		head, length := le.Uint32(rest), le.Uint32(rest[8:])
		f := ReelFrame{Snapshot: head&(1<<31) != 0, Number: head &^ (1 << 31), Tick: le.Uint32(rest[4:]),
			Step: math.Float32frombits(le.Uint32(rest[16:]))}
		count := int(le.Uint32(rest[12:]))
		if length > 0x40000-20 || int(length) > len(rest)-20 {
			return nil, fmt.Errorf("%w: frame %d has a payload of %d bytes", ErrReel, len(r.Frames)+1, length)
		}
		if f.Number < lowest {
			return nil, fmt.Errorf("%w: result 4, frame %d after %d", ErrReel, f.Number, lowest)
		}
		lowest = f.Number
		if !(f.Step >= 0 && f.Step <= 86400) {
			return nil, fmt.Errorf("%w: frame %d steps %v s", ErrReel, f.Number, f.Step)
		}
		records, breaks, err := readReelPayload(rest[20:20+length], count, f.Tick, codec)
		if err != nil {
			return nil, fmt.Errorf("%w: frame %d (tick %d): %v", ErrReel, f.Number, f.Tick, err)
		}
		f.Records, f.Breaks = records, breaks
		r.Frames = append(r.Frames, f)
		rest = rest[20+length:]
	}
	if len(r.Frames) == 0 || !r.Frames[0].Snapshot {
		return nil, fmt.Errorf("%w: error 0x20a, no snapshot first", ErrReel)
	}
	return r, nil
}

// readReelPayload walks a payload as ReplayController_apply_frame does: the frame parts of channel 0 and queue 5
// (the breakable field), 32 skipped bits, then count records of [entity id][ch0][Statescript][queue 2][entities][movement]. A
// reader over the payload alone, so a component's byte padding counts from the payload's first byte (16.2).
func readReelPayload(payload []byte, count int, tick uint32, codec *messages.Codec) ([]EntityBlock, []world.BreakByte, error) {
	r := bits.NewReader(payload)
	if r.Bit() {
		return nil, nil, errors.New("channel 0's frame part carries messages (not read here)")
	}
	var breaks []world.BreakByte
	if r.Bit() {
		if r.Bit() {
			return nil, nil, errors.New("queue 5 carries the whole field as words (not read here)")
		}
		for r.Bit() {
			index := uint8(r.Bits(8))
			breaks = append(breaks, world.BreakByte{Index: index, Value: uint8(r.Bits(8))})
		}
	}
	r.Bits(32)
	var out []EntityBlock
	for i := 0; i < count; i++ {
		e := EntityBlock{Entity: r.EntityID()}
		if r.Bit() {
			if codec == nil {
				return nil, nil, fmt.Errorf("record %d (%08X): channel 0's entity part carries messages", i+1, e.Entity)
			}
			said, err := readReelNotices(r, payload, codec)
			if err != nil {
				return nil, nil, fmt.Errorf("record %d (%08X): channel 0: %v", i+1, e.Entity, err)
			}
			e.Messages = said
		}
		if r.Bit() {
			r.Bit()
			h, err := statescript.ReadChunkHead(r)
			if err != nil {
				return nil, nil, fmt.Errorf("record %d (%08X): a chunk: %v", i+1, e.Entity, err)
			}
			c := &Chunk{First: h.First, Span: h.Span, Part: h.Part, LastPart: h.Last, Payload: &bits.Writer{}}
			for k := 0; k < h.Size; k++ {
				c.Payload.Bit(r.Bit())
			}
			e.Chunk = c
		}
		ch2, err := readCh2(r)
		if err != nil {
			return nil, nil, fmt.Errorf("record %d (%08X): queue 2: %v", i+1, e.Entity, err)
		}
		if !ch2.Empty() {
			e.Ch2 = ch2
		}
		e.Op = int(r.Bits(2))
		if e.Op == world.OpCreate || e.Op == world.OpUpdate {
			length := int(r.Bits(14))
			start := r.Pos()
			if e.Op == world.OpCreate {
				e.Create, err = readCreate(r)
			} else {
				e.Update, err = readComponents(r)
			}
			if err != nil {
				return nil, nil, fmt.Errorf("record %d (%08X): entities: %v", i+1, e.Entity, err)
			}
			if r.Pos() != start+length {
				return nil, nil, fmt.Errorf("record %d (%08X): the entity record ends at bit %d of %d", i+1, e.Entity, r.Pos()-start, length)
			}
		}
		if r.Bit() {
			m, err := readMovementRecord(r)
			if err != nil {
				return nil, nil, fmt.Errorf("record %d (%08X): movement: %v", i+1, e.Entity, err)
			}
			e.Movement = &m
		}
		if r.Bit() {
			r.Bits(16) // milliseconds, kept for the local entity
		}
		if err := r.Err(); err != nil {
			return nil, nil, fmt.Errorf("record %d (%08X): %v", i+1, e.Entity, err)
		}
		out = append(out, e)
	}
	if left := r.Left(); left >= 8 {
		return nil, nil, fmt.Errorf("%d bits after the last record", left)
	}
	return out, breaks, r.Err()
}

// readReelNotices reads channel 0's entity part after its 1 bit: a u32
// count as 32 bits, then from the next whole byte the messages back to back; the bits go on right after the last message's
// last bit (inside its last byte when it ends in bools).
func readReelNotices(r *bits.Reader, payload []byte, codec *messages.Codec) ([]ReelMessage, error) {
	count := int(r.Bits(32))
	if count == 0 {
		return nil, nil
	}
	pos := (r.Pos() + 7) / 8
	var out []ReelMessage
	var last []byte // the last message, header and fields
	for k := 0; k < count; k++ {
		id, value, end, err := codec.ReadMessageAt(payload, pos)
		if err != nil {
			return nil, fmt.Errorf("message %d of %d: %v", k+1, count, err)
		}
		out = append(out, ReelMessage{ID: id, Value: value})
		last = payload[pos:end]
		pos = end
	}
	if tail := codec.TailBitsOf(last); tail > 0 && tail < 8 {
		r.Seek((pos-1)*8 + tail)
	} else {
		r.Seek(pos * 8)
	}
	return out, nil
}

// ReelMessage is an ordered message in a reel record's channel 0 part.
type ReelMessage struct {
	ID    uint32
	Value jamcodec.Message
}
