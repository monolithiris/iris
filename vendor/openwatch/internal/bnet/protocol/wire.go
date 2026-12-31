// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package protocol

import "math"

// The protobuf wire format. A message is a run of fields; each starts with a varint tag, the field number
// shifted left by three bits with the wire type in the low three, followed by its value:
//
//	0 varint integers, bools and enums, seven bits a byte, low bits first
//	1 fixed64 eight bytes, little endian
//	2 length-delimited a varint length and that many bytes: strings, bytes, messages, packed lists
//	3, 4 group a start and an end tag around fields (no message here has a group)
//	5 fixed32 four bytes, little endian
const (
	wireVarint     = 0
	wireFixed64    = 1
	wireBytes      = 2
	wireStartGroup = 3
	wireEndGroup   = 4
	wireFixed32    = 5
)

const (
	maxFieldNumber = 1<<29 - 1
	// maxGroupDepth is how deeply groups may nest inside a field that is skipped.
	maxGroupDepth = 64
)

// writer builds a message: fields are appended in the order they are written.
type writer struct{ buf []byte }

func appendVarint(out []byte, v uint64) []byte {
	for v >= 0x80 {
		out = append(out, byte(v)|0x80)
		v >>= 7
	}
	return append(out, byte(v))
}

func (w *writer) tag(field uint32, wire int) {
	w.buf = appendVarint(w.buf, uint64(field)<<3|uint64(wire))
}

func (w *writer) varint(field uint32, v uint64) {
	w.tag(field, wireVarint)
	w.buf = appendVarint(w.buf, v)
}

func (w *writer) boolean(field uint32, v bool) {
	if v {
		w.varint(field, 1)
	} else {
		w.varint(field, 0)
	}
}

func (w *writer) fixed32(field uint32, v uint32) {
	w.tag(field, wireFixed32)
	w.buf = append(w.buf, byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

func (w *writer) fixed64(field uint32, v uint64) {
	w.tag(field, wireFixed64)
	for i := range 8 {
		w.buf = append(w.buf, byte(v>>(8*i)))
	}
}

func (w *writer) bytes(field uint32, p []byte) {
	w.tag(field, wireBytes)
	w.buf = appendVarint(w.buf, uint64(len(p)))
	w.buf = append(w.buf, p...)
}

func (w *writer) message(field uint32, sub *writer) { w.bytes(field, sub.buf) }

func (w *writer) packedVarints(field uint32, values []uint32) {
	var inner []byte
	for _, v := range values {
		inner = appendVarint(inner, uint64(v))
	}
	w.bytes(field, inner)
}

// consumeVarint reads a varint of at most ten bytes, the tenth no more than 1. It returns the value and its
// length, or a negative length for a varint that is cut short or too long.
func consumeVarint(p []byte) (uint64, int) {
	var v uint64
	for i := range 10 {
		if i == len(p) {
			return 0, -1
		}
		b := p[i]
		if i == 9 {
			if b > 1 {
				return 0, -1
			}
			return v | uint64(b)<<63, 10
		}
		v |= uint64(b&0x7F) << (7 * i)
		if b < 0x80 {
			return v, i + 1
		}
	}
	return 0, -1
}

// consumeTag reads a field tag; the number must be at least 1 and fit an int32.
func consumeTag(p []byte) (number uint64, wire int, n int) {
	v, n := consumeVarint(p)
	if n < 0 || v>>3 == 0 || v>>3 > math.MaxInt32 {
		return 0, 0, -1
	}
	return v >> 3, int(v & 7), n
}

// consumeBytes reads a length and the bytes it counts.
func consumeBytes(p []byte) ([]byte, int) {
	m, n := consumeVarint(p)
	if n < 0 || m > uint64(len(p)-n) {
		return nil, -1
	}
	return p[n : n+int(m)], n + int(m)
}

// consumeFieldValue returns the length of the value of a field of a wire type, or -1 for a malformed one. A
// group runs to the end tag of its own number.
func consumeFieldValue(number uint64, wire int, p []byte, depth int) int {
	switch wire {
	case wireVarint:
		_, n := consumeVarint(p)
		return n
	case wireFixed64:
		if len(p) < 8 {
			return -1
		}
		return 8
	case wireFixed32:
		if len(p) < 4 {
			return -1
		}
		return 4
	case wireBytes:
		_, n := consumeBytes(p)
		return n
	case wireStartGroup:
		if depth < 0 {
			return -1
		}
		start := len(p)
		for {
			inner, innerWire, n := consumeTag(p)
			if n < 0 {
				return -1
			}
			p = p[n:]
			if innerWire == wireEndGroup {
				if inner != number {
					return -1
				}
				return start - len(p)
			}
			if n = consumeFieldValue(inner, innerWire, p, depth-1); n < 0 {
				return -1
			}
			p = p[n:]
		}
	}
	return -1
}

// field is one field of a message as read: its number, wire type, value (a varint or fixed one) or bytes.
type field struct {
	number uint64
	wire   int
	value  uint64
	data   []byte
	raw    []byte // the whole field, tag included
}

// fields calls fn for each field of a message that validate has accepted. A group is passed with its raw
// bytes only.
func fields(p []byte, fn func(f *field)) {
	var f field // one for the whole walk: fn reads it and keeps nothing of it but copies
	for len(p) > 0 {
		number, wire, n := consumeTag(p)
		if n < 0 {
			return
		}
		f = field{number: number, wire: wire}
		rest := p[n:]
		var size int
		switch wire {
		case wireVarint:
			f.value, size = consumeVarint(rest)
		case wireFixed32:
			if size = 4; len(rest) >= 4 {
				f.value = uint64(rest[0]) | uint64(rest[1])<<8 | uint64(rest[2])<<16 | uint64(rest[3])<<24
			}
		case wireFixed64:
			if size = 8; len(rest) >= 8 {
				for i := range 8 {
					f.value |= uint64(rest[i]) << (8 * i)
				}
			}
		case wireBytes:
			f.data, size = consumeBytes(rest)
		default:
			size = consumeFieldValue(number, wire, rest, maxGroupDepth)
		}
		if size < 0 || size > len(rest) {
			return
		}
		f.raw = p[:n+size]
		fn(&f)
		p = rest[size:]
	}
}
