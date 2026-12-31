// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"openwatch/internal/bits"
	"openwatch/internal/game/messages"
	"openwatch/internal/game/statescript"
	"openwatch/internal/game/world"
)

// WorldFrame is a kind-1 datagram of the server as the client reads it: the packet frame, the reliable messages, the
// command ack, the time dilation, the bytes of the breakable field and the entity blocks.
type WorldFrame struct {
	Tick     uint32
	Reliable []messages.ReliableIn
	Ack      uint32
	Dilation world.Dilation
	Breaks   []world.BreakByte
	Entities []EntityBlock
}

// EntityBlock is what one frame says about one entity, channel by channel.
type EntityBlock struct {
	Entity uint32
	// Messages are a reel record's channel 0 messages (ReadReelWith), nil in a live frame.
	Messages []ReelMessage
	// Chunk is its statescript chunk (ch1), nil for none.
	Chunk *Chunk
	// Ch2 is its projectile channel, nil when that channel did not run.
	Ch2 *Ch2
	// Movement is its movement record (ch3), nil for none.
	Movement *Moved
	// Op is its entity channel's operation (world.OpCreate, OpUpdate, OpDestroy), 0 for none.
	Op int
	// Create is a create's record, Update an update's components.
	Create *Create
	Update Components
}

// Chunk is a statescript chunk as a client reads it: its frames, its part (-1: it is whole) and whether that is the last, and its payload's
// bits.
type Chunk struct {
	First, Span int
	Part        int
	LastPart    bool
	Payload     *bits.Writer
}

// Last is the chunk's last frame, the number the client keeps.
func (c *Chunk) Last() int { return c.First + c.Span }

// Create is a create record: a map placeable by its index, or a 003 definition with its flags, transform, skin theme and
// movement-state block; then the components.
type Create struct {
	Placeable  bool
	Index      uint32
	Definition uint64 // the 003 GUID (type 0x04), 0 for a placeable
	Flags      int
	Position   [3]float32
	Rotation   [4]float32
	SkinTheme  uint32
	Golden     bool
	Movement   *Moved
	Components Components
}

// Components are an update body's components, by index: each field the body set, by its number. An "id" or a scalar is
// a uint64, a "dbid" a world.DBID, a "string" a string, a "blob:N" N bytes, an "f32" a float32, a list its items.
type Components map[int]map[int]any

// Has reports whether the component is there.
func (c Components) Has(index int) bool { _, ok := c[index]; return ok }

// Uint is a field read as a number, false when it is not there.
func (c Components) Uint(index, field int) (uint64, bool) {
	v, ok := c[index][field]
	if !ok {
		return 0, false
	}
	n, ok := v.(uint64)
	return n, ok
}

// ErrFrame is the error of a frame the reader cannot take apart.
var ErrFrame = errors.New("servertest: a frame the client cannot read")

// ReadWorldFrame reads a world frame's payload as the client does.
func ReadWorldFrame(payload []byte, codec *messages.Codec) (*WorldFrame, error) {
	return readWorldFrame(payload, codec, moveRings{})
}

// readWorldFrame reads a world frame's payload with the movement records the client has so far, and adds its own to them.
func readWorldFrame(payload []byte, codec *messages.Codec, rings moveRings) (*WorldFrame, error) {
	r := bits.NewReader(payload)
	f, count, err := readHead(r, codec)
	if err != nil {
		return nil, err
	}
	for i := 0; i < count; i++ {
		e, err := readEntity(r, f.Tick, rings)
		if err != nil {
			return nil, fmt.Errorf("%w: entity %d of %d (%08X): %v", ErrFrame, i+1, count, e.Entity, err)
		}
		if e.Op == world.OpCreate || e.Op == world.OpDestroy {
			delete(rings, e.Entity)
		}
		f.Entities = append(f.Entities, e)
	}
	if err := r.Err(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFrame, err)
	}
	if left := r.Left(); left >= 8 {
		return nil, fmt.Errorf("%w: %d bits after the last entity", ErrFrame, left)
	}
	return f, nil
}

// readHead reads a frame up to its entity blocks (world's writeHead): the packet frame, the messages, the ack, the time
// dilation, the channel flags and the breakable field's bytes; and the number of entity blocks that follow.
func readHead(r *bits.Reader, codec *messages.Codec) (*WorldFrame, int, error) {
	f := &WorldFrame{Tick: uint32(r.VarA())}
	reliable, unreliable, err := codec.ReadChannel(r)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: its messages: %v", ErrFrame, err)
	}
	if len(unreliable) > 0 {
		return nil, 0, fmt.Errorf("%w: the server sent %d unreliable messages", ErrFrame, len(unreliable))
	}
	// ReadChannel leaves the reader at the last message's final bit, where messages.WriteChannel starts the next channel
	f.Reliable = reliable
	f.Ack = uint32(r.VarA())
	f.Dilation = world.Dilation(r.Bits(4))
	if r.Bit() {
		return nil, 0, fmt.Errorf("%w: a ping time", ErrFrame)
	}
	if !r.Bit() {
		return nil, 0, fmt.Errorf("%w: the entity channel reset", ErrFrame)
	}
	for r.Bit() {
		f.Breaks = append(f.Breaks, world.BreakByte{Index: uint8(r.Bits(8)), Value: uint8(r.Bits(8))})
	}
	count := int(r.Bits(7))
	if err := r.Err(); err != nil {
		return nil, 0, fmt.Errorf("%w: %v", ErrFrame, err)
	}
	return f, count, nil
}

// readEntity reads one entity block: its id, then a bit per channel in order, a 0 ending the block (world's writeEntity).
func readEntity(r *bits.Reader, tick uint32, rings moveRings) (EntityBlock, error) {
	e := EntityBlock{Entity: r.EntityID()}
	if !r.Bit() {
		return e, errors.New("ch0 does not run")
	}
	if !r.Bit() {
		return e, r.Err()
	}
	if r.Bit() {
		r.Bit() // a bit the reader skips
		h, err := statescript.ReadChunkHead(r)
		if err != nil {
			return e, fmt.Errorf("a chunk: %w", err)
		}
		c := &Chunk{First: h.First, Span: h.Span, Part: h.Part, LastPart: h.Last, Payload: &bits.Writer{}}
		for range h.Size {
			c.Payload.Bit(r.Bit())
		}
		e.Chunk = c
	}
	if !r.Bit() {
		return e, r.Err()
	}
	ch2, err := readCh2(r)
	if err != nil {
		return e, fmt.Errorf("ch2: %w", err)
	}
	if !ch2.Empty() {
		e.Ch2 = ch2
	}
	if !r.Bit() {
		return e, r.Err()
	}
	if r.Bit() {
		m, err := rings.read(r, e.Entity, tick)
		if err != nil {
			return e, fmt.Errorf("ch3: %w", err)
		}
		e.Movement = &m
	}
	if !r.Bit() {
		return e, r.Err()
	}
	e.Op = int(r.Bits(2))
	if e.Op == 0 {
		return e, errors.New("ch4 runs with no operation")
	}
	if e.Op != world.OpDestroy {
		length := int(r.Bits(14))
		start := r.Pos()
		var err error
		if e.Op == world.OpCreate {
			e.Create, err = readCreate(r)
		} else {
			e.Update, err = readComponents(r)
		}
		if err != nil {
			return e, fmt.Errorf("ch4: %w", err)
		}
		if r.Pos() != start+length {
			return e, fmt.Errorf("ch4: the record ends at bit %d of %d", r.Pos()-start, length)
		}
	}
	if r.Bit() {
		return e, errors.New("ch5 runs")
	}
	return e, r.Err()
}

// ReadCreate reads a create record on its own (written at origin 0, as world.Create and world.CreatePlaceable make it).
func ReadCreate(record []byte) (*Create, error) { return readCreate(bits.NewReader(record)) }

// ReadUpdate reads an update record on its own, at origin 0.
func ReadUpdate(record []byte) (Components, error) { return readComponents(bits.NewReader(record)) }

// readCreate reads a create record (world.Create, world.CreatePlaceable).
func readCreate(r *bits.Reader) (*Create, error) {
	c := &Create{}
	if r.Bit() {
		c.Placeable, c.Index = true, uint32(r.Bits(32))
		if r.Bit() { // a movement block (world.CreatePlaceableMoving)
			m, err := readMovement(r)
			if err != nil {
				return nil, err
			}
			c.Movement = &m
		}
		var err error
		c.Components, err = readComponents(r)
		return c, err
	}
	var index uint64
	switch {
	case r.Bit():
		index = r.Bits(12)
	case r.Bit():
		index = r.Bits(20)
	default:
		index = r.Bits(32)
	}
	c.Definition = 0x0400000000000000 | index
	c.Flags = int(r.Bits(8))
	if c.Flags&world.WithSkin != 0 {
		if c.Flags&world.SkinTheme == 0 {
			return nil, errors.New("a skin by its GUID")
		}
		c.SkinTheme, c.Golden = uint32(r.Bits(32)), r.Bit()
	}
	if c.Flags&world.WithTransform != 0 {
		for i := range c.Position {
			c.Position[i] = r.F32()
		}
		for i := range c.Rotation {
			c.Rotation[i] = r.F32()
		}
	}
	if c.Flags&(world.WithTransform|world.WithScale) != 0 {
		for range 3 {
			r.F32() // the scale
		}
	}
	if c.Flags&world.WithMovement != 0 {
		m, err := readMovement(r)
		if err != nil {
			return nil, err
		}
		c.Movement = &m
	}
	var err error
	c.Components, err = readComponents(r)
	return c, err
}

// readComponents reads an update body (world's writeComponents): the count, then per component its index, a pad to the
// payload's byte, its mask and the fields the mask sets, each as world.FieldKinds says it is written.
func readComponents(r *bits.Reader) (Components, error) {
	out := Components{}
	for n := r.Bits(8); n > 0; n-- {
		index := int(r.Bits(8))
		kinds := world.FieldKinds(index)
		if kinds == nil {
			return out, fmt.Errorf("component %d has no field table", index)
		}
		r.Align()
		var mask []byte
		for k := r.Bits(8); k > 0; k-- {
			mask = append(mask, byte(r.Bits(8)))
		}
		fields := map[int]any{}
		for number, kind := range kinds {
			if number/8 >= len(mask) || mask[number/8]>>(number%8)&1 == 0 {
				continue
			}
			v, err := readField(r, kind)
			if err != nil {
				return out, fmt.Errorf("component %d field %d: %w", index, number, err)
			}
			fields[number] = v
		}
		out[index] = fields
		if r.Err() != nil {
			return out, r.Err()
		}
	}
	return out, r.Err()
}

var scalarBits = map[string]int{"u8": 8, "s8": 8, "s16": 16, "u16": 16, "u32": 32, "s32": 32, "u64": 64}

// readField reads one field as world's writeValue writes its kind.
func readField(r *bits.Reader, kind string) (any, error) {
	switch {
	case kind == "id":
		r.Align()
		return byteMasked(r), nil
	case kind == "dbid":
		return world.DBID{byteMasked(r), byteMasked(r)}, nil
	case kind == "struct": // a stat pair: its id, then its f32
		r.Align()
		stat := byteMasked(r)
		return world.StatPair{Stat: stat, Value: r.F32()}, nil
	case kind == "entity":
		return r.Bits(32), nil
	case kind == "string":
		r.Align()
		text := make([]byte, r.Bits(32))
		for i := range text {
			text[i] = byte(r.Bits(8))
		}
		return string(text), nil
	case strings.HasPrefix(kind, "blob:"):
		size, _ := strconv.Atoi(kind[5:])
		data := make([]byte, size)
		for i := range data {
			data[i] = byte(r.Bits(8))
		}
		return data, nil
	case kind == "lease[]":
		r.Align()
		blocks := make([][]byte, r.Bits(32))
		for i := range blocks {
			blocks[i] = make([]byte, 21)
			for k := range blocks[i] {
				blocks[i][k] = byte(r.Bits(8))
			}
		}
		return blocks, nil
	case kind == "firetarget[]":
		r.Align()
		targets := make([]world.FireTarget, r.Bits(32))
		for i := range targets {
			targets[i] = world.FireTarget{Slot: uint32(r.Bits(32)), Entity: uint32(r.Bits(32))}
		}
		return targets, nil
	case strings.HasSuffix(kind, "[]"):
		size, ok := scalarBits[strings.TrimSuffix(kind, "[]")]
		if !ok {
			return nil, fmt.Errorf("a list of %q", kind)
		}
		r.Align()
		items := make([]uint64, r.Bits(32))
		for i := range items {
			items[i] = r.Bits(size)
		}
		return items, nil
	case kind == "f32":
		return r.F32(), nil
	case kind == "struct": // component 64's StatPair (fields 0-4): its stat as an id, then its f32 (world's writeValue)
		r.Align()
		return world.StatPair{Stat: byteMasked(r), Value: r.F32()}, r.Err()
	}
	size, ok := scalarBits[kind]
	if !ok {
		return nil, fmt.Errorf("a field of kind %q", kind)
	}
	return r.Bits(size), nil
}

// byteMasked is a u64 sent as a mask of its non-zero bytes and those bytes, the lowest first.
func byteMasked(r *bits.Reader) uint64 {
	mask, number := r.Bits(8), uint64(0)
	for k := 0; k < 8; k++ {
		if mask>>k&1 != 0 {
			number |= r.Bits(8) << (8 * k)
		}
	}
	return number
}
