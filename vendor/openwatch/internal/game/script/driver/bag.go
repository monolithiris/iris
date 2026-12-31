// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// ErrBag is what every error of a parameter bag wraps.
var ErrBag = errors.New("the parameter bag does not read")

// The type byte in front of a value of a bag, and the byte a container has in place of a key's type for the key 0.
const (
	bagBool    = 1
	bagInt     = 2
	bagFloat   = 3
	bagGUID    = 4
	bagText    = 5
	bagVec3    = 6
	bagNone    = 8 // 8 and 9 have no bytes
	bagNone9   = 9
	bagEntity  = 10
	bagText11  = 11 // read as 5 is
	bagArray   = 12
	bagKeyZero = 0xFF
)

// ReadBag reads the parameters of a game message a client sends (21616, its blob "parameters"), as the client's own decoder 0x1BA79D0
// does: three compact u64 (the last is the message), a flag byte, the parameters, and the sender and the instigator, two u32. Of these
// only the parameters are taken, by the low 16 bits of their keys, since the graphs name them so. HYPOTHESIS: a parameter that is a
// list of one stands for its element (hero select's pick sends its one hero in such a list, heroselect.PickBag); a live hero select
// whose graph then stores no hero refutes it.
//
// The bag is a client's: a count in it is only a bound of the reading, nothing is allocated by it, and the first error ends the reading.
func ReadBag(bag []byte) (*runtime.Params, error) {
	r := &bagReader{bag: bag}
	for range 3 {
		r.compact()
	}
	r.u8()
	params := &runtime.Params{ByID: map[int]expr.Value{}}
	for n := r.length(); n > 0 && r.err == nil; n-- {
		id := int(r.compact() & 0xFFFF)
		value := r.tagged()
		if list, ok := value.(expr.Array); ok && len(list) == 1 {
			value = list[0]
		}
		params.ByID[id] = value
	}
	r.take(8) // the sender and the instigator
	if r.err == nil && r.pos != len(bag) {
		r.err = fmt.Errorf("%d bytes after its end", len(bag)-r.pos)
	}
	if r.err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBag, r.err)
	}
	return params, nil
}

// bagReader reads a bag from its front. After its first error every read gives 0 and moves nothing.
type bagReader struct {
	bag   []byte
	pos   int
	depth int // the containers being read
	err   error
}

// maxBagDepth is how deeply containers may nest: a graph's parameters are flat or a list, so a deeper bag is a client's own.
const maxBagDepth = 4

// take is the next n bytes, nil when the bag has fewer left.
func (r *bagReader) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if len(r.bag)-r.pos < n {
		r.err = fmt.Errorf("%d bytes wanted at %d of %d", n, r.pos, len(r.bag))
		return nil
	}
	r.pos += n
	return r.bag[r.pos-n : r.pos]
}

func (r *bagReader) u8() byte {
	if b := r.take(1); b != nil {
		return b[0]
	}
	return 0
}

func (r *bagReader) le16() uint16 {
	if b := r.take(2); b != nil {
		return binary.LittleEndian.Uint16(b)
	}
	return 0
}

func (r *bagReader) le32() uint32 {
	if b := r.take(4); b != nil {
		return binary.LittleEndian.Uint32(b)
	}
	return 0
}

func (r *bagReader) le64() uint64 {
	if b := r.take(8); b != nil {
		return binary.LittleEndian.Uint64(b)
	}
	return 0
}

// compact reads a u64 without its zero bytes: bit i of the first byte says that byte i follows.
func (r *bagReader) compact() uint64 {
	var v uint64
	mask := r.u8()
	for i := range 8 {
		if mask>>i&1 != 0 {
			v |= uint64(r.u8()) << (8 * i)
		}
	}
	return v
}

// length reads an unsigned number of 1, 2, 4 or 9 bytes, by its first.
func (r *bagReader) length() uint64 {
	b := r.u8()
	switch {
	case b < 0x80:
		return uint64(b)
	case b < 0xC0:
		return uint64(b&0x3F)<<8 | uint64(r.u8())
	case b < 0xFF:
		return r.wide(b & 0x3F)
	}
	return r.le64()
}

// signed reads a signed number of as many bytes: bit 7 of the first is its sign, bits 6 and 5 tell its size.
func (r *bagReader) signed() int {
	b := r.u8()
	if b == 0xFF {
		return int(r.le64())
	}
	n := int(b & 0x3F)
	switch {
	case b&0x60 == 0x60:
		n = int(r.wide(b & 0x1F))
	case b&0x40 != 0:
		n = int(b&0x1F)<<8 | int(r.u8())
	}
	if b&0x80 != 0 {
		return -n
	}
	return n
}

// wide is the 4-byte number whose highest bits are top: bits 16 to 23 come next, then the low 16.
func (r *bagReader) wide(top byte) uint64 {
	high := uint64(top)<<24 | uint64(r.u8())<<16
	return high | uint64(r.le16())
}

// float reads a float32. A NaN or an infinity is refused: no client of the game writes one into a parameter, and the graphs'
// arithmetic, comparisons and the positions they move things to would carry it into the match.
func (r *bagReader) float() float64 {
	v := float64(math.Float32frombits(r.le32()))
	if math.IsNaN(v) || math.IsInf(v, 0) {
		if r.err == nil {
			r.err = fmt.Errorf("a float that is not finite at %d", r.pos)
		}
		return 0
	}
	return expr.F32(v)
}

// text reads the bytes up to a 0, which it skips.
func (r *bagReader) text() string {
	if r.err != nil {
		return ""
	}
	n := bytes.IndexByte(r.bag[r.pos:], 0)
	if n < 0 {
		r.err = fmt.Errorf("a text without an end at %d", r.pos)
		return ""
	}
	return string(r.take(n + 1)[:n])
}

// tagged reads a type byte and the value of that type.
func (r *bagReader) tagged() expr.Value { return r.value(r.u8()) }

func (r *bagReader) value(kind byte) expr.Value {
	if r.err != nil {
		return nil
	}
	switch kind {
	case bagBool:
		return r.u8() != 0
	case bagInt:
		return r.signed()
	case bagFloat:
		return r.float()
	case bagGUID:
		return expr.Asset{GUID: r.le64()}
	case bagText, bagText11:
		return r.text()
	case bagVec3:
		return expr.Vec3{X: r.float(), Y: r.float(), Z: r.float()}
	case bagNone, bagNone9:
		return nil
	case bagEntity:
		return expr.Entity{ID: r.le32()}
	case bagArray:
		n := r.signed()
		if r.err == nil && (n < 0 || n > len(r.bag)) {
			r.err = fmt.Errorf("a container of %d at %d", n, r.pos)
		}
		if r.err != nil {
			return nil
		}
		if r.depth >= maxBagDepth {
			r.err = fmt.Errorf("containers nested past %d", maxBagDepth)
			return nil
		}
		r.depth++
		defer func() { r.depth-- }()
		list := expr.Array{}
		for range n {
			if key := r.u8(); key != bagKeyZero {
				r.value(key) // the order of the elements is enough
			}
			item := r.tagged()
			if r.err != nil {
				return nil
			}
			list = append(list, item)
		}
		return list
	}
	r.err = fmt.Errorf("a value of type %d at %d", kind, r.pos)
	return nil
}
