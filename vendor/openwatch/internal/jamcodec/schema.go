// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package jamcodec is the JAM message codec, driven by the client's own message schemas.
//
// data/schemas_174.json holds the layouts of the lobby's messages as the 1.74 client registers them. It maps a
// protocol CRC (hex) to its messages, and a message id to its list of fields. Decoded values are maps keyed by the
// field's in-memory offset ("+0x78"), with nested maps for structs and slices for arrays.
//
// How each field type is written:
//
//	0 bool one bit, lowest bit first
//	1-9 little-endian integers of 1, 2, 4 or 8 bytes
//	10, 11 f32, f64
//	12, 13 UTF-8 string ending in a zero byte
//	14 struct its fields, inline
//	15 blob u32 length, then the bytes
//	arrays u32 count, then the elements (fixed-size arrays have no count)
//
// Bools fill bytes across the whole message: a run of bools goes on over the edges of structs, array
// elements and fixed arrays, and only a byte-sized write (a number, string, blob or array count) starts a new
// byte. In message 20802 the 5 flags of +0x108 and the first 4 of +0x10D form one run of 9 bits.
//
// Go types of decoded values: bool, uint64 (unsigned integers), int64 (signed integers), float64 (f32 and
// f64), string, []byte, Message (a struct) and []any (an array).
package jamcodec

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"openwatch/internal/jamgroups"
)

// Field types.
const (
	typeBool   = 0
	typeU8a    = 1
	typeU8b    = 2
	typeI8     = 3
	typeU16    = 4
	typeI16    = 5
	typeU32    = 6
	typeI32    = 7
	typeU64    = 8
	typeI64    = 9
	typeF32    = 10
	typeF64    = 11
	typeString = 12
	typeStrAlt = 13
	typeStruct = 14
	typeBlob   = 15
)

// maxArrayCount: arrays longer than this are only accepted when the rest of the frame could hold them.
const maxArrayCount = 0x40000

// prefixedProtocols carry a leading u32 (always 0) between the protocol byte and the message id.
var prefixedProtocols = map[uint32]bool{jamgroups.Permissions: true, jamgroups.Groups: true, jamgroups.GameBrowser: true}

// Message is a decoded or to-be-encoded message: values keyed by field offset ("+0x78").
type Message = map[string]any

// Field is one entry of a message schema.
type Field struct {
	Type   int     `json:"type"`
	Off    int     `json:"off"`
	Size   int     `json:"size"`
	Count  int     `json:"count"` // -1: a counted array; above 1: a fixed-size array
	Array  bool    `json:"array"`
	Fields []Field `json:"fields"`
	name   string  // "+0x78", the key of its value in a message; Load fills it, as every encode asks it of every field
}

func (f Field) key() string { return f.name }

func nameFields(fields []Field) {
	for i := range fields {
		f := &fields[i]
		f.name = "+0x" + strings.ToUpper(strconv.FormatInt(int64(f.Off), 16))
		nameFields(f.Fields)
	}
}

func (f Field) hasCountPrefix() bool { return f.Array || f.Count == -1 }

// Schemas holds all lobby protocol schemas, keyed by protocol CRC and message id. Nothing changes it after Load, so any
// number of goroutines may use it; the field lists it returns are shared and must not be changed.
type Schemas struct {
	groups   map[uint32]map[uint32][]Field
	firstIDs map[uint32]uint32
}

// Load reads the contents of schemas_174.json.
func Load(raw []byte) (*Schemas, error) {
	var file map[string]map[string][]Field
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("jamcodec: schemas: %w", err)
	}
	s := &Schemas{groups: map[uint32]map[uint32][]Field{}, firstIDs: map[uint32]uint32{}}
	for crcHex, messages := range file {
		crc, err := strconv.ParseUint(crcHex, 16, 32)
		if err != nil {
			return nil, fmt.Errorf("jamcodec: protocol %q: %w", crcHex, err)
		}
		group := map[uint32][]Field{}
		first := uint32(0xFFFFFFFF)
		for idText, fields := range messages {
			id, err := strconv.ParseUint(idText, 10, 32)
			if err != nil {
				return nil, fmt.Errorf("jamcodec: message %q: %w", idText, err)
			}
			nameFields(fields)
			group[uint32(id)] = fields
			first = min(first, uint32(id))
		}
		s.groups[uint32(crc)] = group
		s.firstIDs[uint32(crc)] = first
	}
	return s, nil
}

// TailBits is how many bits of a message's last byte are on the wire when the message ends in a run of bools: the run's
// length modulo 8, 0 when the message does not end in bools (or the run fills whole bytes). An array at the end is not
// looked into, since how many bools its last element ends with is only known from the data. The game client reads a
// message as a bit stream and carries on at the bit after its last one, not at the next byte, so a frame that goes on
// after such a message has to start at that bit (see the messages package).
func (s *Schemas) TailBits(crc, msgID uint32) (int, error) {
	fields, err := s.Fields(crc, msgID)
	if err != nil {
		return 0, err
	}
	var leaves []Field
	var walk func(fields []Field)
	walk = func(fields []Field) {
		for _, f := range fields {
			if f.Type == typeStruct && !f.hasCountPrefix() && f.Count <= 1 {
				walk(f.Fields)
			} else {
				leaves = append(leaves, f)
			}
		}
	}
	walk(fields)
	run := 0
	for i := len(leaves) - 1; i >= 0; i-- {
		f := leaves[i]
		if f.Type != typeBool || f.hasCountPrefix() || f.Count > 1 {
			break
		}
		run++
	}
	return run % 8, nil
}

// Groups lists the protocol group CRCs the schemas know, in ascending order.
func (s *Schemas) Groups() []uint32 {
	out := make([]uint32, 0, len(s.groups))
	for crc := range s.groups {
		out = append(out, crc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// IDs lists the message ids of a protocol, in ascending order; none for a protocol the schemas do not know.
func (s *Schemas) IDs(crc uint32) []uint32 {
	out := make([]uint32, 0, len(s.groups[crc]))
	for id := range s.groups[crc] {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Fields returns the schema of one message.
func (s *Schemas) Fields(crc, msgID uint32) ([]Field, error) {
	fields, ok := s.groups[crc][msgID]
	if !ok {
		return nil, fmt.Errorf("jamcodec: no schema for protocol %08X message %d", crc, msgID)
	}
	return fields, nil
}

// Base is the lowest message id of a protocol. The wire carries ids as an offset from it.
func (s *Schemas) Base(crc uint32) (uint32, error) {
	base, ok := s.firstIDs[crc]
	if !ok {
		return 0, fmt.Errorf("jamcodec: unknown protocol %08X", crc)
	}
	return base, nil
}

// Header is the bytes of a frame before the message fields: the protocol's wire byte, the u32 of the
// prefixed protocols, then the message id as an offset. The offset is one byte, so an id more than 255 above the
// protocol's lowest, or below it, has no header.
func (s *Schemas) Header(crc uint32, wire byte, msgID uint32) ([]byte, error) {
	base, err := s.Base(crc)
	if err != nil {
		return nil, err
	}
	if msgID < base || msgID-base > 0xFF {
		return nil, fmt.Errorf("jamcodec: message %d is not in protocol %08X", msgID, crc)
	}
	out := []byte{wire}
	if prefixedProtocols[crc] {
		out = append(out, 0, 0, 0, 0)
	}
	return append(out, byte(msgID-base)), nil
}

// Split returns the message id and the fields of a frame that Header began.
func (s *Schemas) Split(crc uint32, frame []byte) (uint32, []byte, error) {
	base, err := s.Base(crc)
	if err != nil {
		return 0, nil, err
	}
	start := 1
	if prefixedProtocols[crc] {
		start = 5
	}
	if len(frame) <= start {
		return 0, nil, fmt.Errorf("jamcodec: frame of %d bytes has no message id", len(frame))
	}
	return base + uint32(frame[start]), frame[start+1:], nil
}
