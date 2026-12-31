// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package world

import (
	"errors"
	"fmt"
	"math"
	"sync"

	"openwatch/internal/bits"
	"openwatch/internal/game/messages"
)

// Create writes a create record for an entity of a 003 definition. skinTheme is the skin theme GUID (0 leaves the
// definition's own look) and golden the theme's golden weapon.
type CreateOptions struct {
	Flags    int
	Position [3]float32
	Rotation [4]float32 // x y z w
	Movement *Movement
	// FrameBack is how many frames before CreateBase the movement state is (CreateFrameBack). A create with a movement block
	// must name it: 0 (DefaultCreate) is no frame named, and Create refuses it.
	FrameBack  int
	SkinTheme  uint32
	GoldenSkin bool
	// Scale is the entity's scale; zero in every axis is 1.
	Scale [3]float32
}

// DefaultCreate is the options of a plain create: a transform and a scale, an upright rotation. It names no movement frame:
// a caller that adds a movement block sets FrameBack (CreateFrameBack), else Create refuses the record.
func DefaultCreate() CreateOptions {
	return CreateOptions{Flags: WithTransform | WithScale, Rotation: [4]float32{0, 0, 0, 1}}
}

// ErrCreateFrame is a create with a movement block that names no frame (CreateOptions.FrameBack 0).
var ErrCreateFrame = errors.New("world: a create with a movement block names no frame (CreateOptions.FrameBack)")

// CreateFrameBack puts a create's movement state at frame: the block's frame is written as CreateBase - frame and the
// client takes it off its base CreateBase (WriteMovement), so the state sits at the frame itself. The client keeps the
// create's state as the newest of the entity's server states and takes a later movement
// record into that ring only when the record's frame is above the newest one's: client reads the ring
// count [ring+0x414] (0: the record is taken), gets the newest entry and skips the record when
// entry +0x08 >= the record's frame, unsigned. A state one frame back (0xFFFFFFFE) is newer than every record the entity
// will get, so an entity made so and moved later stands where it was made on the client (sh9/sh10 entpos: the barriers;
// the static spectator camera's jumps). A create with no movement block leaves the ring empty (count 0) and takes the
// first record whatever its frame.
func CreateFrameBack(frame int) int {
	return int(uint32(CreateBase) - uint32(frame))
}

// Create is a create record for an entity of a 003 definition. origin is where the record will sit in the
// payload, for its byte padding.
func Create(origin int, definition uint64, components Components, o CreateOptions) (*Record, error) {
	flags := o.Flags
	if o.Movement != nil {
		flags |= WithMovement
	}
	if o.SkinTheme != 0 {
		flags |= WithSkin | SkinTheme
	}
	out := NewRecord(origin)
	out.Definition = definition
	out.Bit(false)
	out.GUIDIndex(definition)
	out.Bits(uint64(flags), 8)
	if o.SkinTheme != 0 {
		out.Bits(uint64(o.SkinTheme&0x7FFFFFFF), 32) // bit 31 off: no remap
		out.Bit(o.GoldenSkin)
	}
	if flags&WithTransform != 0 {
		for _, v := range o.Position {
			out.F32(v)
		}
		for _, v := range o.Rotation {
			out.F32(v)
		}
	}
	if flags&(WithTransform|WithScale) != 0 {
		for i := 0; i < 3; i++ {
			if o.Scale[i] != 0 {
				out.F32(o.Scale[i])
			} else {
				out.F32(1)
			}
		}
	}
	if o.Movement != nil {
		if o.FrameBack == 0 {
			return nil, ErrCreateFrame
		}
		base := uint32(CreateBase)
		if err := WriteMovement(&out.Writer, o.Movement, o.FrameBack, &base); err != nil {
			return nil, err
		}
	}
	if err := writeComponents(out, components, false); err != nil {
		return nil, err
	}
	if flags&WithParticipant != 0 {
		out.Declared = append(out.Declared, 74)
	}
	return out, out.Err()
}

// CreatePlaceable is a create record for a map placeable the server owns: the client takes the definition and
// the transform from its map data. The entity id must be 0x80000000 | n.
func CreatePlaceable(origin int, index uint32) (*Record, error) {
	out := NewRecord(origin)
	out.Bit(true)
	out.Bits(uint64(index), 32)
	out.Bit(false) // keep the map's transform
	if err := writeComponents(out, nil, false); err != nil {
		return nil, err
	}
	return out, out.Err()
}

// CreatePlaceableWith is CreatePlaceable with the replicated components of the entity's create body.
func CreatePlaceableWith(origin int, index uint32, components Components) (*Record, error) {
	out := NewRecord(origin)
	out.Bit(true)
	out.Bits(uint64(index), 32)
	out.Bit(false) // keep the map's transform
	if err := writeComponents(out, components, false); err != nil {
		return nil, err
	}
	return out, out.Err()
}

// CreatePlaceableMoving is CreatePlaceableWith for a placeable with the movement component: the override bit is set and a
// movement block follows, read by the same reader as a definition create's (client create reader: the placeable path
// reads the index, then one bit; with the bit set it calls the movement state reader on the
// create's state, which
// makes [rbp+0x268] a state so takes the entity's place and turn from it; the map's place, turn and scale were read
// from the placeable's map state before, scale at [rbp+0xC0]). Without the block the movement component
// starts from the base state, scale 1.0. frameBack is CreateFrameBack of the state's frame, as Create's.
func CreatePlaceableMoving(origin int, index uint32, components Components, state *Movement, frameBack int) (*Record, error) {
	if frameBack == 0 {
		return nil, ErrCreateFrame
	}
	out := NewRecord(origin)
	out.Bit(true)
	out.Bits(uint64(index), 32)
	out.Bit(true) // a movement block follows
	base := uint32(CreateBase)
	if err := WriteMovement(&out.Writer, state, frameBack, &base); err != nil {
		return nil, err
	}
	if err := writeComponents(out, components, false); err != nil {
		return nil, err
	}
	return out, out.Err()
}

// Update is an update record.
func Update(origin int, components Components) (*Record, error) {
	out := NewRecord(origin)
	if err := writeComponents(out, components, true); err != nil {
		return nil, err
	}
	return out, out.Err()
}

// EntityUpdate is what one frame says about one entity: a statescript chunk (ch1), a movement record (ch3)
// and/or an entity-channel record (ch4).
type EntityUpdate struct {
	// the fields with pointers first, so the collector stops scanning a record at its last one (MEASURED 2026-12-19, e2e
	// TestPerfFight at 60 s: 107 MB of records made; laid out so, a record is 96 bytes, not 112)
	Build    func(origin int) (*Record, error) // for create and update
	Movement *Movement
	Chunk    *bits.Writer // a statescript chunk
	// Ch2 is the projectile channel's bits after its own bit, or nil.
	Ch2 *bits.Writer
	// Stream is told when the chunk arrives.
	Stream any
	// Relative marks a movement record that may go against an earlier record of its entity (a body's, a bot's, a pet's, a made
	// entity's or a moving object's); Against, when not
	// nil, is that record's state and AgainstFrame its frame, a record the client is known to have (MovementRecordAgainst).
	Against *Movement
	Op      int
	// ChunkLast is the chunk's last frame, to know when the client has it.
	ChunkLast int
	// ChunkFirst is the chunk's first frame: a chunk covers an older one of its stream that begins at or after it, which the
	// client's enqueue then deletes.
	ChunkFirst   int
	Entity       uint32
	AgainstFrame uint32
	// Resend sends it again when its datagram is lost.
	Resend bool
	// Yields marks a movement record that gives way in a frame that cannot carry every record: it goes in the room the others
	// leave (a map object that stands still; a body's record and the owner's own never wait behind one).
	Yields bool
	// Late marks a delta of an entity another client drives, which gives way to the movement records in a frame that cannot
	// carry every record: a newer delta replaces it while it waits and carries what it held, and a body's place goes stale in
	// every tick it misses.
	Late     bool
	Relative bool // see Against
}

// NewEntityUpdate is an update of an entity that is sent again when its datagram is lost.
func NewEntityUpdate(entity uint32) *EntityUpdate { return &EntityUpdate{Entity: entity, Resend: true} }

var errTooLong = errors.New("world: an entity record is at most 16383 bits")

// writeEntity writes an entity into out, which starts at bit start of the payload.
func writeEntity(out *bits.Writer, start int, item *EntityUpdate, tick *uint32) error {
	out.EntityID(item.Entity)
	out.Bit(true) // ch0 reads nothing but takes its bit
	if item.Op == 0 && item.Movement == nil && item.Chunk == nil && item.Ch2 == nil {
		out.Bit(false)
		return nil
	}
	out.Bit(true) // ch1 runs
	if item.Chunk != nil {
		out.Bit(true)  // a chunk follows
		out.Bit(false) // a bit the reader skips
		out.Append(item.Chunk)
	} else {
		out.Bit(false)
	}
	if item.Op == 0 && item.Movement == nil && item.Ch2 == nil {
		out.Bit(false)
		return nil
	}
	if item.Ch2 == nil {
		out.Bits(0b001, 3) // ch2 runs, no event, no state
	} else {
		out.Bit(true)                 // ch2 runs
		out.AppendAt(item.Ch2, start) // its byte views start at a byte of the payload (the stuck direction, StuckRecord)
	}
	out.Bit(true) // ch3 runs
	if item.Movement != nil {
		out.Bit(true)
		var err error
		if item.Against != nil && tick != nil {
			_, err = appendMovementRecordAgainst(out, item.Movement, item.Against, item.AgainstFrame, *tick)
		} else {
			_, err = AppendMovementRecord(out, item.Movement, tick)
		}
		if err != nil {
			return err
		}
	} else {
		out.Bit(false)
	}
	if item.Op == 0 {
		out.Bit(false)
		return nil
	}
	out.Bit(true) // ch4 runs
	out.Bits(uint64(item.Op), 2)
	if item.Op != OpDestroy {
		if item.Build == nil {
			return fmt.Errorf("world: entity %d has an operation but nothing to build", item.Entity)
		}
		record, err := item.Build(start + out.Len() + 14)
		if err != nil {
			return err
		}
		if record.Len() >= 1<<14 {
			return errTooLong
		}
		out.Bits(uint64(record.Len()), 14)
		out.Append(&record.Writer)
	}
	out.Bit(false) // ch5: nothing, the end of this entity
	return nil
}

// MaxEntities is the most entities in a frame: the count is 7 bits.
const MaxEntities = 127

// ErrNoRoom is the error of a frame whose messages alone do not fit its size.
var ErrNoRoom = errors.New("world: the messages do not fit the frame")

// Dilation is the ch3 time dilation: how the client's command clock runs until the next frame. The frame sync stores it
// and each clock step scales the elapsed time by it.
type Dilation uint8

// The bits of a Dilation.
const (
	Slower Dilation = 1 // x(1 - 0.625%); wins over Faster
	Faster Dilation = 2 // x(1 + 0.625%)
	Coarse Dilation = 8 // the step is 2.5% instead of 0.625%
)

// writeHead writes a frame up to the entity count: the tick, the messages, the ack and the channel flags.
func writeHead(out *bits.Writer, tick, ack uint32, dilation Dilation, reliable []messages.Reliable, unreliable [][]byte, breaks []BreakByte) error {
	out.VarA(uint64(tick))
	if err := messages.WriteChannel(out, reliable, unreliable); err != nil {
		return err
	}
	out.VarA(uint64(ack))
	out.Bits(uint64(dilation), 4)
	out.Bit(false) // no ping time
	out.Bit(true)  // ch4: keep
	// ch5: the map's breakable field, the bytes still owed: a 1 bit, the byte's index and its value, and a 0 bit to end the list
	// (the client breaks every prop whose bit went from 1 to 0; docs/MAP-OBJECTS.md, "Breakable props")
	WriteBreakList(out, breaks)
	return out.Err()
}

// WriteBreakList writes bytes of the breakable field as the list reads: per byte a 1 bit, its index and its value,
// then a 0 bit.
func WriteBreakList(out *bits.Writer, breaks []BreakByte) {
	for _, b := range breaks {
		out.Bit(true)
		out.Bits(uint64(b.Index), 8)
		out.Bits(uint64(b.Value), 8)
	}
	out.Bit(false)
}

// BreakByte is a byte of the map's breakable field (one bit a prop: 1 intact, 0 broken) that the client has to be told.
type BreakByte struct{ Index, Value uint8 }

// MaxBreakBytes is how many bytes of the field one frame carries.
const MaxBreakBytes = 16

// Frame is a kind-1 payload. The messages are messages.WriteChannel's; they are written into the frame itself,
// because their padding is to a byte of the payload.
func Frame(tick, ack uint32, reliable []messages.Reliable, unreliable [][]byte, entities []*EntityUpdate) ([]byte, error) {
	out := &bits.Writer{}
	if err := writeHead(out, tick, ack, 0, reliable, unreliable, nil); err != nil {
		return nil, err
	}
	if len(entities) > MaxEntities {
		return nil, fmt.Errorf("world: at most %d entities per frame", MaxEntities)
	}
	out.Bits(uint64(len(entities)), 7)
	for _, item := range entities {
		if err := writeEntity(out, 0, item, &tick); err != nil {
			return nil, err
		}
	}
	return out.Bytes()
}

var chunkFrameOverhead = func() [3]int {
	var head, record, chunk bits.Writer
	var breaks [MaxBreakBytes]BreakByte
	if err := writeHead(&head, math.MaxUint32, math.MaxUint32, 0xF, nil, nil, breaks[:]); err != nil {
		panic(err)
	}
	start := head.Len() + 7
	var overhead [3]int
	for i, entity := range [...]uint32{0, 1 << 8, 1 << 16} {
		record.Reset()
		if err := writeEntity(&record, start, &EntityUpdate{Entity: entity, Chunk: &chunk}, nil); err != nil {
			panic(err)
		}
		overhead[i] = start + record.Len()
	}
	return overhead
}()

// ChunkRoom is how many bits a chunk can have when its record carries nothing else and has a frame of maxBytes to itself, under the
// largest head a frame can have: the widest tick and ack and a full breakable field (MaxBreakBytes), no message. A longer chunk is cut into
// parts (statescript.Parts).
func ChunkRoom(entity uint32, maxBytes int) int {
	index := entity & 0x1FFFFFFF // EntityID writes the low 29 bits as VarB.
	switch {
	case index < 1<<8:
		return max(0, 8*maxBytes-chunkFrameOverhead[0])
	case index < 1<<16:
		return max(0, 8*maxBytes-chunkFrameOverhead[1])
	default:
		return max(0, 8*maxBytes-chunkFrameOverhead[2])
	}
}

// Written is a frame as FrameFit wrote it.
type Written struct {
	Payload []byte
	Sent    []int // the indexes of the entities written, in order
	// Oversized are the indexes of entities left out of a frame that held nothing else: they fit no frame.
	Oversized []int
}

// FrameFit is Frame in at most maxBytes. The messages must fit, or the error is ErrNoRoom. The entities go in their
// order while they fit, at most MaxEntities: one that does not fit is left out, and so is every later update of its
// entity, so that an entity's updates keep their order. Each entity is written at the bit it starts at, because its
// values pad to bytes of the payload.
func FrameFit(tick, ack uint32, dilation Dilation, reliable []messages.Reliable, unreliable [][]byte, entities []*EntityUpdate, maxBytes int) (Written, error) {
	return FrameFitBreaks(tick, ack, dilation, reliable, unreliable, entities, nil, maxBytes)
}

// fitScratch are the streams of one FrameFitBreaks call, kept for the next: a frame is fitted up to three times.
type fitScratch struct {
	out, body, entity bits.Writer
	leftOut           map[uint32]bool // kept grown: a queue that piled up leaves out thousands of entities
	sent              [MaxEntities]int
}

var frameScratch = sync.Pool{New: func() any { return &fitScratch{leftOut: map[uint32]bool{}} }}

// FrameFitBreaks is FrameFit with bytes of the breakable field in the frame's fifth section.
func FrameFitBreaks(tick, ack uint32, dilation Dilation, reliable []messages.Reliable, unreliable [][]byte, entities []*EntityUpdate, breaks []BreakByte, maxBytes int) (Written, error) {
	return FrameFitInto(Written{}, tick, ack, dilation, reliable, unreliable, entities, breaks, maxBytes)
}

// FrameFitInto is FrameFitBreaks with the payload and the sent indexes written over room's, which the caller owns: they are gone
// when it next writes there. A client's datagram is sealed from its payload at once (server.Client.send): MEASURED 2026-12-19, e2e
// TestPerfFight at 60 s, a payload of its own each was 46 MB of the fight's allocation.
func FrameFitInto(room Written, tick, ack uint32, dilation Dilation, reliable []messages.Reliable, unreliable [][]byte, entities []*EntityUpdate, breaks []BreakByte, maxBytes int) (Written, error) {
	scratch := frameScratch.Get().(*fitScratch)
	defer frameScratch.Put(scratch)
	out, body, w := &scratch.out, &scratch.body, &scratch.entity
	out.Reset()
	body.Reset()
	if err := writeHead(out, tick, ack, dilation, reliable, unreliable, breaks); err != nil {
		return Written{}, err
	}
	start := out.Len() + 7 // the entities start after their count
	most := 8*maxBytes - start
	if most < 0 {
		return Written{}, ErrNoRoom
	}
	alone := len(reliable) == 0 && len(unreliable) == 0
	var written Written
	sent := scratch.sent[:0]
	leftOut := scratch.leftOut
	clear(leftOut)
	for k, item := range entities {
		if len(sent) == MaxEntities {
			break // no later entity goes, and none is written
		}
		if leftOut[item.Entity] {
			continue
		}
		// an entity whose chunk and ch2 bits alone overrun the room is left out unwritten, when writing it could not fail
		fits := body.Len()+leastBits(item) <= most
		if fits {
			w.Reset()
			if err := writeEntity(w, start+body.Len(), item, &tick); err != nil {
				return Written{}, err
			}
			fits = body.Len()+w.Len() <= most
		}
		if !fits {
			leftOut[item.Entity] = true
			if alone && len(sent) == 0 {
				written.Oversized = append(written.Oversized, k)
			}
			continue
		}
		body.Append(w)
		sent = append(sent, k)
	}
	out.Bits(uint64(len(sent)), 7)
	out.Append(body)
	payload, err := out.AppendBytes(room.Payload[:0])
	if err != nil {
		return Written{}, err
	}
	written.Payload = payload
	written.Sent = append(room.Sent[:0], sent...)
	return written, nil
}

// leastBits is at most the bits writeEntity writes for an entity: all of its chunk and of its ch2 bits, whatever their padding.
// It is 0 for one that builds a record or carries a movement record, whose writing can fail: only writing it tells.
func leastBits(item *EntityUpdate) int {
	if item.Movement != nil || (item.Op != 0 && item.Op != OpDestroy) {
		return 0
	}
	n := 0
	if item.Chunk != nil {
		n += item.Chunk.Len()
	}
	if item.Ch2 != nil {
		n += item.Ch2.Len()
	}
	return n
}

// EulerUnits are the three angles the client reads an object's orientation from, of a rotation (x y z w), in 1/65536 turn: the yaw
// about the vertical, the tilt about x and the roll about z (the inverse of the client's matrix, see Movement.Tilt).
func EulerUnits(q [4]float64) (yaw, tilt, roll int) {
	x, y, z, w := q[0], q[1], q[2], q[3]
	r02, r22 := 2*(x*z+y*w), 1-2*(x*x+y*y)
	r12 := 2 * (y*z - x*w)
	r10, r11 := 2*(x*y+z*w), 1-2*(x*x+z*z)
	units := func(radians float64) int {
		n := int(math.RoundToEven(radians * 65536 / (2 * math.Pi)))
		return int(int16(n))
	}
	return units(math.Atan2(r02, r22)), units(math.Asin(math.Max(-1, math.Min(1, -r12)))), units(math.Atan2(r10, r11))
}
