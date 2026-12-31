// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package bits

import (
	"errors"
	"math"
)

// EOF is set when a read goes past the end of the stream.
var EOF = errors.New("bits: the bit stream ends here")

// Reader reads a bit stream written by Writer (or by the game). After an error every read returns 0.
type Reader struct {
	data []byte
	pos  int
	err  error
}

// NewReader reads data from its first bit.
func NewReader(data []byte) *Reader { return &Reader{data: data} }

// Err is the first error, or nil.
func (r *Reader) Err() error { return r.err }

// Pos is the number of bits read.
func (r *Reader) Pos() int { return r.pos }

// Left is the number of bits not read yet.
func (r *Reader) Left() int { return len(r.data)*8 - r.pos }

// Bit reads one bit.
func (r *Reader) Bit() bool { return r.Bits(1) == 1 }

// Bits reads count bits as an unsigned number; count is at most 64.
func (r *Reader) Bits(count int) uint64 {
	if r.err != nil {
		return 0
	}
	if count < 0 || count > 64 || r.pos+count > len(r.data)*8 {
		r.err = EOF
		return 0
	}
	var value uint64
	for i := 0; i < count; i++ {
		if r.data[(r.pos+i)/8]>>((r.pos+i)%8)&1 != 0 {
			value |= 1 << i
		}
	}
	r.pos += count
	return value
}

// Signed reads count bits as a two's complement number.
func (r *Reader) Signed(count int) int64 {
	value := r.Bits(count)
	if count < 1 || count > 64 || value>>(count-1) == 0 {
		return int64(value)
	}
	if count == 64 {
		return int64(value)
	}
	return int64(value) - 1<<count
}

// VarA reads what Writer.VarA wrote.
func (r *Reader) VarA() uint64 {
	if r.Bit() {
		return r.Bits(18)
	}
	if r.Bit() {
		return r.Bits(24)
	}
	return r.Bits(32)
}

// VarB reads what Writer.VarB wrote.
func (r *Reader) VarB() uint64 { return r.widths(8, 16, 32) }

// WU16 reads what Writer.WU16 wrote.
func (r *Reader) WU16() uint64 { return r.widths(4, 8, 16) }

// WU32 reads what Writer.WU32 wrote.
func (r *Reader) WU32() uint64 { return r.widths(16, 24, 32) }

func (r *Reader) widths(small, middle, large int) uint64 {
	if !r.Bit() {
		return r.Bits(small)
	}
	if !r.Bit() {
		return r.Bits(middle)
	}
	return r.Bits(large)
}

// EntityID reads 2 type bits and VarB: 0x80000000 | type<<29 | value, or 0 when the low 29 bits are 0.
func (r *Reader) EntityID() uint32 {
	kind := uint32(r.Bits(2))
	value := uint32(r.VarB())
	if value&0x1FFFFFFF == 0 {
		return 0
	}
	return 0x80000000 | kind<<29 | value
}

// F32 reads a float32.
func (r *Reader) F32() float32 { return math.Float32frombits(uint32(r.Bits(32))) }

// Align skips to the next byte.
func (r *Reader) Align() {
	r.pos = (r.pos + 7) &^ 7
}

// Rest returns every bit left, moved down to bit 0 and padded to whole bytes.
func (r *Reader) Rest() []byte {
	left := r.Left()
	if r.err != nil || left <= 0 {
		return nil
	}
	var w Writer
	for i := 0; i < left; i++ {
		w.Bits(r.Bits(1), 1)
	}
	out, _ := w.Bytes()
	return out
}

// Data is the bytes being read.
func (r *Reader) Data() []byte { return r.data }

// Seek moves to a bit position, for a reader that was handed to code that parses bytes itself.
func (r *Reader) Seek(bit int) { r.pos = bit }
