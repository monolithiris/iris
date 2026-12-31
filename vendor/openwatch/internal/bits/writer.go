// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package bits is the bit stream of the game link: least significant bit first, as the client's reader
// takes it. Variable-width numbers start with selector bits that pick a width.
//
// Both types keep the first error and ignore later calls, so a caller encodes or decodes a whole record
// and checks Err once. Reading past the end sets EOF; writing a value that does not fit sets ErrOverflow.
package bits

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"
)

// ErrOverflow is set when a value does not fit in the number of bits it is written with.
var ErrOverflow = errors.New("bits: value does not fit")

// Writer builds a bit stream.
type Writer struct {
	buf   []byte
	count int
	err   error
	// marks are the places AlignLater marked, in bits from this stream's start: AppendAt pads each to a byte of the stream
	// this one ends up in.
	marks []int
}

// Reset empties the stream and keeps its buffer for the next one. The bytes past the end of the buffer stay zero, as put needs.
func (w *Writer) Reset() {
	clear(w.buf)
	w.buf, w.count, w.err, w.marks = w.buf[:0], 0, nil, w.marks[:0]
}

// Len is the number of bits written.
func (w *Writer) Len() int { return w.count }

// Err is the first error, or nil.
func (w *Writer) Err() error { return w.err }

// Bytes returns the stream, padded with zero bits to whole bytes, and the first error. A place AlignLater marked is padded
// to a byte of this stream (as AppendAt into an empty stream at base 0).
func (w *Writer) Bytes() ([]byte, error) {
	if len(w.marks) > 0 {
		var out Writer
		out.AppendAt(w, 0)
		return append([]byte(nil), out.buf...), w.err
	}
	return append([]byte(nil), w.buf...), w.err
}

// AppendBytes is Bytes appended to dst: the bytes without a copy of their own.
func (w *Writer) AppendBytes(dst []byte) ([]byte, error) {
	if len(w.marks) > 0 {
		var out Writer
		out.AppendAt(w, 0)
		return append(dst, out.buf...), w.err
	}
	return append(dst, w.buf...), w.err
}

// Equal reports whether other holds the same stream: the same bits, marks and error, so appending either one writes the same.
func (w *Writer) Equal(other *Writer) bool {
	if w == other {
		return true
	}
	if w.count != other.count || w.err != other.err || !slices.Equal(w.marks, other.marks) {
		return false
	}
	n := w.count / 8
	if !bytes.Equal(w.buf[:n], other.buf[:n]) {
		return false
	}
	rest := w.count % 8
	return rest == 0 || (w.buf[n]^other.buf[n])&(1<<rest-1) == 0
}

// Bit writes one bit.
func (w *Writer) Bit(flag bool) {
	if flag {
		w.put(1, 1)
	} else {
		w.put(0, 1)
	}
}

// Bits writes the low count bits of value; count is at most 64.
func (w *Writer) Bits(value uint64, count int) {
	if count < 0 || count > 64 || (count < 64 && value>>count != 0) {
		w.fail(fmt.Errorf("%w: %d in %d bits", ErrOverflow, value, count))
		return
	}
	w.put(value, count)
}

// Signed writes value in two's complement over count bits.
func (w *Writer) Signed(value int64, count int) {
	if count < 1 || count > 64 {
		w.fail(fmt.Errorf("%w: %d bits", ErrOverflow, count))
		return
	}
	mask := uint64(1)<<count - 1
	if count == 64 {
		mask = math.MaxUint64
	}
	w.put(uint64(value)&mask, count)
}

// VarA writes 1+18 bits, 01+24 or 00+32 (the packet frame, the channel 3 ack).
func (w *Writer) VarA(value uint64) {
	switch {
	case value < 1<<18:
		w.put(1, 1)
		w.Bits(value, 18)
	case value < 1<<24:
		w.put(0b10, 2)
		w.Bits(value, 24)
	default:
		w.put(0, 2)
		w.Bits(value, 32)
	}
}

// VarB writes 0+8, 10+16 or 11+32 (entity ids; statescript's variable numbers).
func (w *Writer) VarB(value uint64) { w.widths(value, 8, 16, 32) }

// WU16 writes 0+4, 10+8 or 11+16 (statescript indexes).
func (w *Writer) WU16(value uint64) { w.widths(value, 4, 8, 16) }

// WU32 writes 0+16, 10+24 or 11+32 (statescript frame numbers).
func (w *Writer) WU32(value uint64) { w.widths(value, 16, 24, 32) }

// widths writes selector 0 + small bits, 10 + middle bits or 11 + large bits, the first selector bit first.
func (w *Writer) widths(value uint64, small, middle, large int) {
	switch {
	case value < 1<<small:
		w.put(0, 1)
		w.Bits(value, small)
	case value < 1<<middle:
		w.put(0b01, 2)
		w.Bits(value, middle)
	default:
		w.put(0b11, 2)
		w.Bits(value, large)
	}
}

// GUIDIndex writes the low 32 bits of a GUID as 1+12, 01+20 or 00+32; the type comes from context.
func (w *Writer) GUIDIndex(guid uint64) {
	index := guid & 0xFFFFFFFF
	switch {
	case index < 1<<12:
		w.put(1, 1)
		w.Bits(index, 12)
	case index < 1<<20:
		w.put(0b10, 2)
		w.Bits(index, 20)
	default:
		w.put(0, 2)
		w.Bits(index, 32)
	}
}

// EntityID writes 2 type bits, then VarB of the low 29 bits. The client rebuilds
// 0x80000000 | type<<29 | value; a value of 0 means no entity, and 0 writes that.
func (w *Writer) EntityID(entity uint32) {
	w.put(uint64(entity>>29)&3, 2)
	w.VarB(uint64(entity & 0x1FFFFFFF))
}

// F32 writes a float32 as its 32 bits.
func (w *Writer) F32(value float32) { w.put(uint64(math.Float32bits(value)), 32) }

// Raw writes whole bytes, 8 bits each.
func (w *Writer) Raw(data []byte) {
	if w.err != nil || len(data) == 0 {
		return
	}
	start, shift := w.count/8, w.count%8
	w.count += len(data) * 8
	w.grow(w.count)
	dst := w.buf[start:]
	if shift == 0 {
		copy(dst, data)
		return
	}
	carry := uint64(dst[0])
	for len(data) >= 8 {
		word := binary.LittleEndian.Uint64(data)
		binary.LittleEndian.PutUint64(dst, carry|word<<shift)
		carry = word >> (64 - shift)
		data, dst = data[8:], dst[8:]
	}
	for _, b := range data {
		dst[0] = byte(carry | uint64(b)<<shift)
		carry = uint64(b) >> (8 - shift)
		dst = dst[1:]
	}
	dst[0] = byte(carry)
}

// Align pads with zero bits up to the next byte.
func (w *Writer) Align() {
	w.grow((w.count + 7) &^ 7)
	w.count = (w.count + 7) &^ 7
}

// AlignLater marks this place for a byte view whose start is a byte of the payload the stream ends up in, not of this
// stream (the client's bit reader turned into a byte view, 0x788620, starts at the next byte of the reader's buffer): the
// padding is written when the stream is placed (AppendAt). Len does not count it.
func (w *Writer) AlignLater() { w.marks = append(w.marks, w.count) }

// Marks is how many places AlignLater marked.
func (w *Writer) Marks() int { return len(w.marks) }

// Append writes every bit of other after this stream's bits (AppendAt at base 0).
func (w *Writer) Append(other *Writer) { w.AppendAt(other, 0) }

// AppendFirst writes the first count bits of data, bytes a stream gave (Bytes), after this stream's bits.
func (w *Writer) AppendFirst(data []byte, count int) {
	w.appendBits(&Writer{buf: data[:(count+7)/8], count: count}, 0, count)
}

// AppendKeep writes every bit of other after this stream's bits and keeps the places other marked with AlignLater as places of
// this stream, for the AppendAt that places it to pad: a part of a payload made before the bits that go before it are known.
func (w *Writer) AppendKeep(other *Writer) {
	for _, mark := range other.marks {
		w.marks = append(w.marks, w.count+mark)
	}
	w.appendBits(other, 0, other.count)
}

// AppendAt writes every bit of other after this stream's bits, this stream starting at bit base of the payload: each place
// other marked with AlignLater is padded with zero bits to the next byte of the payload.
func (w *Writer) AppendAt(other *Writer, base int) {
	from := 0
	for _, mark := range other.marks {
		w.appendBits(other, from, mark)
		from = mark
		if missing := (-(base + w.count)) & 7; missing != 0 {
			w.put(0, missing)
		}
	}
	w.appendBits(other, from, other.count)
}

// appendBits writes the bits [from, to) of other.
func (w *Writer) appendBits(other *Writer, from, to int) {
	if w.err != nil {
		return
	}
	if from%8 == 0 {
		whole := (to - from) / 8
		if whole > 0 {
			at := from / 8
			w.Raw(other.buf[at : at+whole])
			from += whole * 8
		}
	}
	for from < to {
		at, skip := from/8, from%8
		var word uint64
		take := 8 - skip
		if at+8 <= len(other.buf) {
			word = binary.LittleEndian.Uint64(other.buf[at:]) >> skip
			take = 64 - skip
		} else {
			word = uint64(other.buf[at] >> skip)
		}
		take = min(take, to-from)
		w.put(word, take)
		from += take
	}
}

func (w *Writer) fail(err error) {
	if w.err == nil {
		w.err = err
	}
}

// put appends the low count bits of value; the caller has checked they fit.
func (w *Writer) put(value uint64, count int) {
	if w.err != nil || count == 0 {
		return
	}
	if count < 64 {
		value &= 1<<count - 1 // only the low count bits are written, whatever else value holds
	}
	w.grow(w.count + count)
	at, skip := w.count/8, w.count%8
	if count <= 56 && at+8 <= cap(w.buf) { // nearly every write: the bytes past the end are zero, and stay so past the bits written
		word := w.buf[at : at+8 : at+8]
		binary.LittleEndian.PutUint64(word, binary.LittleEndian.Uint64(word)|value<<skip)
		w.count += count
		return
	}
	w.buf[at] |= byte(value << skip)
	for done := 8 - skip; done < count; done += 8 {
		at++
		w.buf[at] |= byte(value >> done)
	}
	w.count += count
}

func (w *Writer) grow(bits int) {
	need := (bits + 7) / 8
	if need <= len(w.buf) {
		return
	}
	if need > cap(w.buf) {
		grown := make([]byte, need, max(2*cap(w.buf), need, 64))
		copy(grown, w.buf)
		w.buf = grown
		return
	}
	w.buf = w.buf[:need]
}

// Reserve makes room for this many bits more, for a stream whose size is known beforehand.
func (w *Writer) Reserve(bits int) {
	if need := (w.count + bits + 7) / 8; need > cap(w.buf) {
		grown := make([]byte, len(w.buf), need)
		copy(grown, w.buf)
		w.buf = grown
	}
}
