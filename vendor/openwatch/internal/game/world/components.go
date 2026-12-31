// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package world writes the world frames the server sends in a kind-1 datagram after the message channel.
//
// A frame, as the client reads it:
//
//	var_a packet frame
//	ch0 the message channel (package messages)
//	ch3 var_a ack, 4 bits flags, 1 bit "ping follows" the client drops its commands below ack - 1
//	ch4 1 bit: 1 = keep, 0 resets the entity channel
//	ch5 1 bit: the end of an empty list
//	7 bits: how many entities follow, then per entity its id and one bit per channel in order; a 0 ends the
//	entity, a 1 runs that channel's reader, which has presence bits of its own.
//
// The entity channel takes 2 bits op: 1 create, 2 update, 3 destroy; a create or
// update carries 14 bits of length and that many bits.
//
// A create:
//
//	bit from map: 1 -> 32 bits placeable index, 1 bit transform override (0), then the update body
//	else the 003 definition's GUID index, 8 bits flags,
//	     flags & 0x01: the skin: with 0x40 32 bits of a skin theme (0A6; bit 31 asks for a remap)
//	     and 1 bit for the theme's second (golden) weapon, else a skin (076) GUID index,
//	     flags & 0x08: 3 f32 position and a quaternion (x y z w); flags & 0x08 or 0x04: 3 f32 scale,
//	     flags & 0x02: a movement-state block, then the update body.
//
// Flag 0x10 is the player's own entity (the client adds its command components when 20302 named it), 0x20 adds
// component 74. The transform floats are thrown away on that path. The skin theme's overrides swap the body's
// models, looks and effects when the client loads it.
//
// The update body: 8 bits count, then per component its index, a pad to the next
// byte of the payload, a u8 mask length and the mask (one bit per replicated field in order), then the values of
// the fields that are set. Scalars go as whole bytes; a u64 marked as an id is a byte mask and its non-zero bytes.
//
// The movement-state block is a delta against a reference state (mostly zeros, see
// inputFields). Its field order was verified in client behavior; the command frame, the flags, the aim pitch, the
// throttles and the last command that had any, the ticks in the air, the gravity scale, the frame of the last
// stand-up, the Euler angles, the position, the velocity, the spring offsets and speed and gravity's part of the
// velocity are sent here. The same block, after one bit (0 = against that reference state), is a ch3 movement
// record, which is how a moving entity gets its position: the client only interpolates between the records it
// gets, it never moves another player's body itself. A movement state is only kept when its command frame is
// newer than the newest one the entity has.
package world

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"openwatch/internal/bits"
)

// Entity channel operations.
const (
	OpCreate  = 1
	OpUpdate  = 2
	OpDestroy = 3
)

// Create flags.
const (
	WithSkin        = 0x01
	WithMovement    = 0x02
	WithScale       = 0x04
	WithTransform   = 0x08
	PlayerPath      = 0x10
	WithParticipant = 0x20
	SkinTheme       = 0x40 // the skin is a skin theme, not a skin
)

// Field kinds of a component's replicated fields: "id" is a u64 sent as a byte mask, "dbid" a 16-byte id (low,
// high), "entity" 4 bytes, "blob:N" N raw bytes of a nested struct.
type kinds []string

// kindsOf builds a field list from (count, kind) pairs.
func kindsOf(pairs ...any) kinds {
	var out kinds
	for i := 0; i < len(pairs); i += 2 {
		for n := 0; n < pairs[i].(int); n++ {
			out = append(out, pairs[i+1].(string))
		}
	}
	return out
}

// FieldCount is the number of replicated fields of a component, 0 for one we do not write.
func FieldCount(index int) int { return len(componentFields[index]) }

// FieldKinds are the kinds of a component's replicated fields, in order (nil for one we do not write): what a reader of
// the frames needs to take an update body apart (package servertest).
func FieldKinds(index int) []string { return slices.Clone(componentFields[index]) }

func blobs(n int, size string) kinds {
	out := make(kinds, n)
	for i := range out {
		out[i] = "blob:" + size
	}
	return out
}

// GroupComponent is the group of a player and of the objects the player owns. In a free-for-all everyone is on one team, and the
// client takes two of them as friends only when their group is the same (driver.IsHostile).
const GroupComponent = 96

// componentFields are the replicated fields of the components we send, in order (the client's type objects;
// checked for 26, 29, 44, 74, 75 and 123).
var componentFields = map[int]kinds{
	26: {"id"}, // MFilterBitsComponentData: filter bits (team, spectator)
	// MPlayerComponentData: m_lobbyPlayerID (the key of
	// the client's player cards, 20308), m_battleTag,
	// m_playerLevel, then s32 audio locale, group token, party state and platform, m_rankedLevel (skill rating),
	// m_heroicRank (Top 500 place), m_rankedLevelTier (0-6), m_moderator. All flags 0: raw bytes.
	29: {"dbid", "string", "u32", "s32", "s32", "s32", "s32", "s16", "s16", "s8", "u8"},
	// The fire control's one replicated field (data at the component's +0x180, type, field 0xE3798C00 (m_targets) at +0x78): which
	// entity each slot holds, read by the client's host for STUConfigVarGetAITarget. Elements: m_targetingID
	// the slot, m_targetEntityID the entity. No flags on the fields, so raw bytes, in a list as "lease[]" is: the form is read from the
	// type objects, the client's parse of it seen by run ta4.
	70: {"firetarget[]"},
	44: {"entity", "entity", "entity"}, // MECPossessorData: current, view target, primary possessable
	// The health component: 16 health, 16 armour and 16 shield pools (see Pool), then u32,
	// u32, entity, u8, u8.
	51: append(blobs(48, "20"), "u32", "u32", "entity", "u8", "u8"),
	// MECGameModeParticipant: portrait frame, s16, slot, lfg role,
	// u8, role queue role, can select a hero, u8, u8.
	74: {"id", "s16", "s8", "u8", "u8", "s8", "u8", "u8", "u8"},
	// MECGMPStats: 5 nested {u64, f32} (StatPair), 14 u64, 16 f32 (the on-fire score and threshold
	// among them), u16, u8 (the on-fire flag), 8 u8. See package onfire and stats.
	64: kindsOf(5, "struct", 14, "id", 16, "f32", 1, "u16", 1, "u8", 8, "u8"),
	// The player's equipped items: four sprays, a u64, four emotes, four voice lines, packed
	// u64 each as component 26's field is, then a u8 (SerializerType_U8). See package comms.
	65: kindsOf(13, "id", 1, "u8"),
	// MECPet: m_masterID, the pet master, whose team the client's relation function takes for an entity
	// without one of its own (unverified: which of the client's two replicated types of one entity field is 72's).
	72: {"entity"},
	// The group (GroupComponent): one entity id. In a free-for-all two players or objects with the same group are friends.
	GroupComponent: {"entity"},
	75:             {"id", "id", "id", "id", "id", "id"}, // MECCharacterController: current hero, skin, ..., last valid hero
	// The AI's component: the AI's hero
	// (u64 at +0xd8, no packed flag: eight bytes) and a number (u32 at +0xe0). The name of an entity with it (step 5,
	//) is that hero's name, "%s %llu" with the number above 1.
	92: {"u64", "u32"},
	// The target tags:
	// container<u32> +0x100, the tags the server added on top of the definition's (+0x60), and container<u32> +0x110, those it
	// took off. Each is the low 32 bits of the tag's 0D6 GUID. The client's has-tag test reads +0x60 then +0x100; the
	// server's add appends to +0x100 and drops the tag from +0x110. The client runs none of the nodes that change tags
	// (STUStatescriptStateApplyTargetTags, STUStatescriptActionAddTargetTags, STUStatescriptActionRemoveTargetTags: no client class), so this is the only way it learns them.
	76: {"u32[]", "u32[]"},
	// MECGameMode: u32[], the game mode GUID, ...
	114: {"u32[]", "id", "id", "u64", "u64", "u64", "u64", "s32", "f32", "f32", "u32", "u8", "u8", "u8", "u8", "u8", "u8", "u8", "u8", "u8"},
	123: {"id"}, // MECCharacterBody: the body's hero
	// The broken zones of a breakable prop the server makes (definition component STUMirroredBreakableComponent, a mirrored component, which the
	// client's hash map makes 118): a u16 at +0x90, one bit a zone, 1 broken. The client breaks the prop's model by
	// ~mask (: a prop with component 118 takes its zones from it, one without from the map's field by its first bit
	// and count), plays its pieces and counts the prop dead. INFERRED that the u16 is the
	// component's only replicated field: its field table is not read.
	118: {"u16"},
	90:  {"lease[]"}, // MECPredictor: m_leaseBlocks, owner-only (projectiles)
}

// StatPair is one of component 64's five nested fields (0-4): a stat (062) and its value. verified in client behavior (of the
// 1.74 image): the fields' records name the type at +0x78, +0x88. +0xB8, not
// owner-only (flags 0); its descriptor (16 bytes, align 8) lists a u64 at +0 of the type with the
// packing word 2, as the component's own id fields 5-18 have (sent as a byte mask), and an f32 at +8 (as fields
// 19-34). The nested type's serializer slots are the health pool's, whose
// fields go one after another with no mask of their own (component 51, live). INFERRED: that this one goes so too.
type StatPair struct {
	Stat  uint64
	Value float32
}

// LeaseBlock is a predictor lease: u64 definition, u32 start, u32 stop, u32 first id, u8 per frame.
type LeaseBlock struct {
	Definition uint64
	Start      uint32
	Stop       uint32
	FirstID    uint32
	PerFrame   uint8
}

// DBID is a 16-byte id: low and high halves.
type DBID [2]uint64

// Component is one component of an update body: its index and the values of its replicated fields, in order. A
// nil value leaves the field out; fewer values than fields leave the rest out.
type Component struct {
	Index  int
	Values []any
}

// Components is the update body's components, in the order they are written.
type Components []Component

// Record is a record that knows where it will sit in the frame payload, for its byte padding.
type Record struct {
	bits.Writer
	Origin int
	// Declared are the component indexes the record names, in order; a create's also holds the participant component (74)
	// its WithParticipant flag makes the client build. The wire never carries it: it is what a check of the stock update
	// reader compares an update against.
	Declared []int
	// Definition is a create's 003 definition, 0 for a placeable's or an update.
	Definition  uint64
	updateShape string
	pads        int // the places Pad left to CopyAt, of a record at AnyOrigin
}

// AnyOrigin is the origin of a record that can go to every place in a payload (CopyAt): Pad marks its places and writes no bits.
const AnyOrigin = math.MinInt

// NewRecord starts a record that will begin at bit origin of the payload.
func NewRecord(origin int) *Record { return &Record{Origin: origin} }

// UpdateShape identifies a plain update's ordered components and its explicit field masks. An empty shape cannot replace another update.
func (r *Record) UpdateShape() string { return r.updateShape }

// Pad writes zero bits up to the next byte of the payload.
func (r *Record) Pad() {
	if r.Origin == AnyOrigin {
		r.AlignLater()
		r.pads++
		return
	}
	if missing := (-(r.Origin + r.Len())) & 7; missing != 0 {
		r.Bits(0, missing)
	}
}

// Movable reports whether CopyAt can place the record. A place that something else marked (bits.Writer.AlignLater, a parented movement
// block) is not padded by the origin, so a record with one is built at its origin.
func (r *Record) Movable() bool { return r.Origin == AnyOrigin && r.Marks() == r.pads }

// CopyAt is the record as its writer makes it at origin (Movable). At AnyOrigin the copy can be placed later too.
func (r *Record) CopyAt(origin int) *Record {
	out := &Record{Origin: origin, Declared: r.Declared, Definition: r.Definition}
	if origin == AnyOrigin {
		out.AppendKeep(&r.Writer)
		out.pads = r.pads
		return out
	}
	out.AppendAt(&r.Writer, origin)
	return out
}

// byteMask is a u64 as a mask of its non-zero bytes followed by those bytes, the lowest first.
func byteMask(number uint64) []byte {
	var mask byte
	var body []byte
	for k := 0; k < 8; k++ {
		if b := byte(number >> (8 * k)); b != 0 {
			mask |= 1 << k
			body = append(body, b)
		}
	}
	return append([]byte{mask}, body...)
}

// number reads any Go number as the integer or float a field kind wants.
func asUint(v any) (uint64, error) {
	switch x := v.(type) {
	case int:
		return uint64(int64(x)), nil
	case int8:
		return uint64(int64(x)), nil
	case int16:
		return uint64(int64(x)), nil
	case int32:
		return uint64(int64(x)), nil
	case int64:
		return uint64(x), nil
	case uint:
		return uint64(x), nil
	case uint8:
		return uint64(x), nil
	case uint16:
		return uint64(x), nil
	case uint32:
		return uint64(x), nil
	case uint64:
		return x, nil
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	}
	return 0, fmt.Errorf("world: %T is not an integer", v)
}

func asFloat(v any) (float64, error) {
	switch x := v.(type) {
	case float32:
		return float64(x), nil
	case float64:
		return x, nil
	}
	n, err := asUint(v)
	if err != nil {
		return 0, fmt.Errorf("world: %T is not a number", v)
	}
	return float64(int64(n)), nil
}

func put(kind string, v uint64, size int) []byte {
	out := make([]byte, size)
	switch size {
	case 1:
		out[0] = byte(v)
	case 2:
		binary.LittleEndian.PutUint16(out, uint16(v))
	case 4:
		binary.LittleEndian.PutUint32(out, uint32(v))
	case 8:
		binary.LittleEndian.PutUint64(out, v)
	}
	return out
}

var scalarSizes = map[string]int{"u8": 1, "s8": 1, "s16": 2, "u16": 2, "u32": 4, "s32": 4, "u64": 8}

// writeValue writes one field's value as its kind wants it.
func writeValue(out *Record, kind string, value any) error {
	switch {
	case kind == "id":
		return writeID(out, value)
	case kind == "dbid": // (low, high), each a byte mask and its bytes, not padded
		return writeDBID(out, value)
	case kind == "entity":
		n, err := asUint(value)
		if err != nil {
			return err
		}
		out.Raw(put(kind, n&0xFFFFFFFF, 4))
		return nil
	case kind == "string": // a teString: on a byte, its u32 byte count and the bytes
		text := fmt.Sprint(value)
		out.Pad()
		out.Raw(put(kind, uint64(len(text)), 4))
		out.Raw([]byte(text))
		return nil
	case strings.HasPrefix(kind, "blob:"):
		return writeBlob(out, kind, value)
	case kind == "struct":
		pair, ok := value.(StatPair)
		if !ok {
			return fmt.Errorf("world: a struct field needs a StatPair, got %T", value)
		}
		if err := writeID(out, pair.Stat); err != nil {
			return err
		}
		out.Raw(put("f32", uint64(math.Float32bits(pair.Value)), 4))
		return nil
	case kind == "lease[]":
		return writeLeases(out, kind, value)
	case kind == "firetarget[]":
		return writeFireTargets(out, kind, value)
	case strings.HasSuffix(kind, "[]"):
		return writeList(out, kind, value)
	case kind == "f32":
		f, err := asFloat(value)
		if err != nil {
			return err
		}
		out.Raw(put(kind, uint64(math.Float32bits(float32(f))), 4))
		return nil
	}
	size, ok := scalarSizes[kind]
	if !ok {
		return fmt.Errorf("world: unknown field kind %q", kind)
	}
	n, err := asUint(value)
	if err != nil {
		return err
	}
	out.Raw(put(kind, n, size))
	return nil
}

func writeID(out *Record, value any) error {
	n, err := asUint(value)
	if err != nil {
		return err
	}
	out.Pad()
	out.Raw(byteMask(n))
	return nil
}

func writeDBID(out *Record, value any) error {
	halves, ok := value.(DBID)
	if !ok {
		return fmt.Errorf("world: a dbid needs a DBID, got %T", value)
	}
	for _, half := range halves {
		out.Raw(byteMask(half))
	}
	return nil
}

func writeBlob(out *Record, kind string, value any) error {
	size, _ := strconv.Atoi(kind[5:])
	var data []byte
	switch x := value.(type) {
	case []byte:
		data = x
	default:
		return fmt.Errorf("world: a blob needs bytes, got %T", value)
	}
	if len(data) != size {
		return fmt.Errorf("world: %s needs %d bytes, got %d", kind, size, len(data))
	}
	out.Raw(data)
	return nil
}

func writeLeases(out *Record, kind string, value any) error {
	blocks, ok := value.([]LeaseBlock)
	if !ok {
		return fmt.Errorf("world: lease[] needs []LeaseBlock, got %T", value)
	}
	out.Pad()
	out.Raw(put(kind, uint64(len(blocks)), 4))
	for _, b := range blocks {
		var raw [21]byte
		binary.LittleEndian.PutUint64(raw[0:], b.Definition)
		binary.LittleEndian.PutUint32(raw[8:], b.Start)
		binary.LittleEndian.PutUint32(raw[12:], b.Stop)
		binary.LittleEndian.PutUint32(raw[16:], b.FirstID)
		raw[20] = b.PerFrame
		out.Raw(raw[:])
	}
	return nil
}

// FireTarget is one element of the fire control's field: the entity a slot holds.
type FireTarget struct {
	Slot   uint32
	Entity uint32
}

func writeFireTargets(out *Record, kind string, value any) error {
	targets, ok := value.([]FireTarget)
	if !ok {
		return fmt.Errorf("world: firetarget[] needs []FireTarget, got %T", value)
	}
	out.Pad()
	out.Raw(put(kind, uint64(len(targets)), 4))
	for _, t := range targets {
		out.Raw(put(kind, uint64(t.Slot), 4))
		out.Raw(put(kind, uint64(t.Entity), 4))
	}
	return nil
}

func writeList(out *Record, kind string, value any) error {
	items, ok := value.([]uint32)
	if !ok {
		return fmt.Errorf("world: %s needs []uint32, got %T", kind, value)
	}
	out.Pad()
	out.Raw(put(kind, uint64(len(items)), 4))
	for _, item := range items {
		out.Raw(put(kind, uint64(item), scalarSizes[kind[:len(kind)-2]]))
	}
	return nil
}

// WriteComponents writes a create's component block (count, then each component) for a create built by hand (a parented
// movement block that Create does not write).
func WriteComponents(out *Record, components Components) error {
	return writeComponents(out, components, false)
}

// writeComponents writes the update body.
func writeComponents(out *Record, components Components, update bool) error {
	out.Bits(uint64(len(components)), 8)
	for _, c := range components {
		out.Declared = append(out.Declared, c.Index)
	}
	var shapeBuf [32]byte
	shape := shapeBuf[:0]
	var header [2 + math.MaxUint8]byte
	for _, c := range components {
		fields, ok := componentFields[c.Index]
		if !ok {
			return fmt.Errorf("world: component %d has no field table", c.Index)
		}
		if len(c.Values) > len(fields) {
			return fmt.Errorf("world: component %d has %d fields, got %d values", c.Index, len(fields), len(c.Values))
		}
		mask := header[2 : 2+(len(fields)+7)/8]
		clear(mask)
		for k, v := range c.Values {
			if v != nil {
				mask[k>>3] |= 1 << (k & 7)
			}
		}
		if update {
			header[0], header[1] = byte(c.Index), byte(len(mask))
			shape = append(shape, header[:2+len(mask)]...)
		}
		out.Bits(uint64(c.Index), 8)
		out.Pad()
		out.Bits(uint64(len(mask)), 8)
		out.Raw(mask)
		for k, value := range c.Values {
			if value != nil {
				if err := writeValue(out, fields[k], value); err != nil {
					return err
				}
			}
		}
	}
	if update {
		out.updateShape = string(shape)
	}
	return nil
}

// Health pools: a pool is a u32 id (0 = none), f32 max, f32 current, u32 type (0
// health, 1 armour, 2 shields: the client reads array t for type t), then four bytes. The HUD bar
// draws a pool as health, armour or shields only when byte 17 is 1 and byte 18 is 0, else as
// over-health in another colour; 1 is the client's own default for byte 17. The four bytes are the
// pool's PoolFlags; Pool writes OwnPool's.
const (
	PoolsPerKind = 16
	HealthPool   = 0
	ArmourPool   = 1
	ShieldsPool  = 2
)

// Pool is one pool's 20 bytes.
func Pool(id, kind int, most, now float32) []byte {
	out := make([]byte, 20)
	binary.LittleEndian.PutUint32(out[0:], uint32(id))
	binary.LittleEndian.PutUint32(out[4:], math.Float32bits(most))
	binary.LittleEndian.PutUint32(out[8:], math.Float32bits(now))
	binary.LittleEndian.PutUint32(out[12:], uint32(kind))
	copy(out[16:], []byte{0, 1, 0, 1})
	return out
}

// PoolFlags are a pool's four flag bytes, by the names the client registers for them (MirroredHealthPool,
// the field registrar is called with hash 0E8A5C8E m_transient at +0x10, 64839023 m_recoverable at +0x11,
// BFA825EA m_actAsUnrecoverable at +0x12 and 30465518 m_intrinsic at +0x13; the registers the same names at
// the same offsets). The client's flagged sums add a pool only when m_recoverable is set and
// m_actAsUnrecoverable clear, and its HUD bar draws any other pool as over-health in another colour.
type PoolFlags struct {
	Transient, Recoverable, ActAsUnrecoverable, Intrinsic bool
}

// OwnPool are the flags of an entity's own pools: recoverable and
// intrinsic, as the body graph 0033's HealthPool states set them (n1, n3, n8: m_recoverable 1, m_isIntrinsic 1, m_transient 0).
var OwnPool = PoolFlags{Recoverable: true, Intrinsic: true}

// Counted reports whether the client's flagged sums add a pool with these flags (:
// m_recoverable set and m_actAsUnrecoverable clear).
func (f PoolFlags) Counted() bool { return f.Recoverable && !f.ActAsUnrecoverable }

// PartPool is a pool part with its flag bytes.
func PartPool(id, kind int, most, now float32, flags PoolFlags) []byte {
	out := Pool(id, kind, most, now)
	for i, set := range []bool{flags.Transient, flags.Recoverable, flags.ActAsUnrecoverable, flags.Intrinsic} {
		out[16+i] = 0
		if set {
			out[16+i] = 1
		}
	}
	return out
}

// Health is component 51 with a body's pools: health (now of most) and, when the body has them, full armour and
// shields. The ids follow the order 0033 begins the pools in, shields, armour, health (unverified: the client
// only tests an id for 0).
func Health(now, most, armour, shields float32) Component {
	parts := make([]any, 3*PoolsPerKind)
	id := 1
	for _, p := range []struct {
		kind int
		top  float32
	}{{ShieldsPool, shields}, {ArmourPool, armour}} {
		if p.top > 0 {
			parts[p.kind*PoolsPerKind] = Pool(id, p.kind, p.top, p.top)
			id++
		}
	}
	parts[HealthPool*PoolsPerKind] = Pool(id, HealthPool, most, now)
	return Component{Index: 51, Values: parts}
}
