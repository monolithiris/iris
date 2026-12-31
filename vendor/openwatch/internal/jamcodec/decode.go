// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package jamcodec

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"unicode/utf8"
)

// ErrDecode is wrapped by every error a malformed message causes.
var ErrDecode = errors.New("jamcodec: cannot decode")

// Per-message decode budgets preventing OOM from deeply nested or bit-packed array bombs.
const (
	maxDecodeNodes = 256_000
	maxDecodeBytes = 8 << 20
)

type decodeBudget struct {
	nodes    int64
	bytes    int64
	maxNodes int64
	maxBytes int64
}

func (b *decodeBudget) limits() (int64, int64) {
	mn, mb := b.maxNodes, b.maxBytes
	if mn <= 0 {
		mn = maxDecodeNodes
	}
	if mb <= 0 {
		mb = maxDecodeBytes
	}
	return mn, mb
}

func (b *decodeBudget) take(nodes, bytes int64) error {
	mn, mb := b.limits()
	if nodes < 0 || bytes < 0 || b.nodes+nodes > mn || b.bytes+bytes > mb {
		return decodeErr("message exceeds decode budget")
	}
	b.nodes += nodes
	b.bytes += bytes
	return nil
}

func (b *decodeBudget) reserve(nodes, bytes uint64) error {
	mn, mb := b.limits()
	if nodes > uint64(mn) || bytes > uint64(mb) {
		return decodeErr("message exceeds decode budget")
	}
	return b.take(int64(nodes), int64(bytes))
}

func decodeErr(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrDecode, fmt.Sprintf(format, args...))
}

// bitRun is the byte that the current run of bools is filling.
type bitRun struct {
	byteAt int
	bit    int // 8 means no byte is open
}

func (b *bitRun) close() { b.bit = 8 }

// Decode decodes a message body with the default budget. With strict, bytes left over are an error.
func (s *Schemas) Decode(crc, msgID uint32, body []byte, strict bool) (Message, error) {
	return s.DecodeLimited(crc, msgID, body, strict, maxDecodeNodes, maxDecodeBytes)
}

// DecodeLimited decodes a message body using explicit node and allocation byte budgets (for example tighter pre-login limits).
func (s *Schemas) DecodeLimited(crc, msgID uint32, body []byte, strict bool, maxNodes, maxBytes int64) (Message, error) {
	fields, err := s.Fields(crc, msgID)
	if err != nil {
		return nil, err
	}
	run := bitRun{bit: 8}
	budget := decodeBudget{maxNodes: maxNodes, maxBytes: maxBytes}
	value, pos, err := readFields(fields, body, 0, &run, &budget)
	if err != nil {
		return nil, err
	}
	if strict && pos != len(body) {
		return nil, decodeErr("%d bytes left over", len(body)-pos)
	}
	return value, nil
}

// Read decodes the message whose fields start at pos, which is within data or at its end: the value and where the
// message ends. The game link packs messages back to back with no length.
func (s *Schemas) Read(crc, msgID uint32, data []byte, pos int) (Message, int, error) {
	fields, err := s.Fields(crc, msgID)
	if err != nil {
		return nil, 0, err
	}
	if pos < 0 || pos > len(data) {
		return nil, 0, decodeErr("position %d is outside the %d bytes", pos, len(data))
	}
	run := bitRun{bit: 8}
	var budget decodeBudget
	return readFields(fields, data, pos, &run, &budget)
}

// ReadBits is Read with the end as a bit position: the bit after the message's last one. A message that ends in a run of
// bools ends inside its last byte, and the game client's channel reader carries on at that bit, not at the next byte
// (Schemas.TailBits; unlike TailBits it sees the bools an array at the end holds, since it has the data).
func (s *Schemas) ReadBits(crc, msgID uint32, data []byte, pos int) (Message, int, error) {
	fields, err := s.Fields(crc, msgID)
	if err != nil {
		return nil, 0, err
	}
	if pos < 0 || pos > len(data) {
		return nil, 0, decodeErr("position %d is outside the %d bytes", pos, len(data))
	}
	run := bitRun{bit: 8}
	var budget decodeBudget
	value, end, err := readFields(fields, data, pos, &run, &budget)
	if err != nil {
		return nil, 0, err
	}
	if run.bit < 8 && run.byteAt == end-1 {
		return value, run.byteAt*8 + run.bit, nil
	}
	return value, end * 8, nil
}

func readFields(fields []Field, data []byte, pos int, run *bitRun, budget *decodeBudget) (Message, int, error) {
	if err := budget.reserve(1, 128+uint64(len(fields))*32); err != nil {
		return nil, 0, err
	}
	out := Message{}
	for _, field := range fields {
		var (
			value any
			err   error
		)
		switch {
		case field.hasCountPrefix():
			run.close()
			var count uint32
			count, pos, err = readU32(data, pos, "array count")
			if err != nil {
				return nil, 0, err
			}
			rem := uint64(len(data) - pos)
			if field.Type == typeBool {
				if uint64(count) > rem*8 || count > maxArrayCount {
					return nil, 0, decodeErr("array count %d too large", count)
				}
			} else if count > maxArrayCount || (field.Type != typeStruct && uint64(count) > rem) {
				return nil, 0, decodeErr("array count %d too large", count)
			}
			value, pos, err = readValues(field, uint64(count), data, pos, run, budget)
		case field.Count > 1:
			value, pos, err = readValues(field, uint64(field.Count), data, pos, run, budget)
		default:
			value, pos, err = readValue(field, data, pos, run, budget)
		}
		if err != nil {
			return nil, 0, err
		}
		out[field.key()] = value
	}
	return out, pos, nil
}

func readValues(field Field, count uint64, data []byte, pos int, run *bitRun, budget *decodeBudget) ([]any, int, error) {
	if count > maxDecodeNodes {
		return nil, 0, decodeErr("array count %d exceeds decode budget", count)
	}
	if err := budget.reserve(1, 24+count*16); err != nil {
		return nil, 0, err
	}
	values := []any{}
	for i := uint64(0); i < count; i++ {
		value, next, err := readValue(field, data, pos, run, budget)
		if err != nil {
			return nil, 0, err
		}
		values = append(values, value)
		pos = next
	}
	return values, pos, nil
}

// readValue reads one element of a field and returns it with the next position.
func readValue(field Field, data []byte, pos int, run *bitRun, budget *decodeBudget) (any, int, error) {
	switch field.Type {
	case typeBool:
		if err := budget.take(1, 16); err != nil {
			return nil, 0, err
		}
		if run.bit >= 8 {
			if pos >= len(data) {
				return nil, 0, decodeErr("bool past end")
			}
			run.byteAt, run.bit = pos, 0
			pos++
		}
		value := data[run.byteAt]>>run.bit&1 == 1
		run.bit++
		return value, pos, nil
	case typeStruct:
		return readFields(field.Fields, data, pos, run, budget)
	}
	run.close()
	switch field.Type {
	case typeString, typeStrAlt:
		end := indexZero(data, pos)
		if end < 0 {
			return nil, 0, decodeErr("unterminated string")
		}
		if err := budget.reserve(1, 16+uint64(end-pos)); err != nil {
			return nil, 0, err
		}
		return decodeUTF8(data[pos:end]), end + 1, nil
	case typeBlob:
		size, start, err := readU32(data, pos, "blob length")
		if err != nil {
			return nil, 0, err
		}
		if uint64(start)+uint64(size) > uint64(len(data)) {
			return nil, 0, decodeErr("blob past end")
		}
		if err := budget.reserve(1, 24+uint64(size)); err != nil {
			return nil, 0, err
		}
		return append([]byte{}, data[start:start+int(size)]...), start + int(size), nil
	}
	if err := budget.take(1, 16); err != nil {
		return nil, 0, err
	}
	return readScalar(field.Type, data, pos)
}

func readScalar(kind int, data []byte, pos int) (any, int, error) {
	size, ok := scalarSize(kind)
	if !ok {
		return nil, 0, decodeErr("unknown field type %d", kind)
	}
	if pos+size > len(data) {
		return nil, 0, decodeErr("scalar past end")
	}
	b := data[pos : pos+size]
	var value any
	switch kind {
	case typeU8a, typeU8b:
		value = uint64(b[0])
	case typeI8:
		value = int64(int8(b[0]))
	case typeU16:
		value = uint64(binary.LittleEndian.Uint16(b))
	case typeI16:
		value = int64(int16(binary.LittleEndian.Uint16(b)))
	case typeU32:
		value = uint64(binary.LittleEndian.Uint32(b))
	case typeI32:
		value = int64(int32(binary.LittleEndian.Uint32(b)))
	case typeU64:
		value = binary.LittleEndian.Uint64(b)
	case typeI64:
		value = int64(binary.LittleEndian.Uint64(b))
	case typeF32:
		value = float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
	case typeF64:
		value = math.Float64frombits(binary.LittleEndian.Uint64(b))
	}
	return value, pos + size, nil
}

// scalarSize is the width in bytes of a scalar field type.
func scalarSize(kind int) (int, bool) {
	switch kind {
	case typeU8a, typeU8b, typeI8:
		return 1, true
	case typeU16, typeI16:
		return 2, true
	case typeU32, typeI32, typeF32:
		return 4, true
	case typeU64, typeI64, typeF64:
		return 8, true
	}
	return 0, false
}

func readU32(data []byte, pos int, what string) (uint32, int, error) {
	if pos+4 > len(data) {
		return 0, 0, decodeErr("%s past end", what)
	}
	return binary.LittleEndian.Uint32(data[pos:]), pos + 4, nil
}

func indexZero(data []byte, from int) int {
	for i := from; i < len(data); i++ {
		if data[i] == 0 {
			return i
		}
	}
	return -1
}

// decodeUTF8 turns bytes into a string, replacing each invalid byte with U+FFFD. The client sends valid UTF-8, for which
// this is the identity.
func decodeUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	out := make([]rune, 0, len(b))
	for len(b) > 0 {
		r, size := utf8.DecodeRune(b)
		out = append(out, r)
		b = b[size:]
	}
	return string(out)
}
