// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package stu reads Overwatch's structured data ("STU") assets: the version 2 container the 1.74 client uses for its
// statescript graphs, entity definitions, records and the rest. The container holds typed instances whose fields are
// found by hash; which fields a class has, and how each is read, is the registry's (package schema).
//
// The reader is tolerant: an instance of a class the registry does not know, and a field it cannot read, are skipped
// with a diagnostic and the rest of the asset is still read, since every instance and every field says how long it is.
package stu

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"

	"openwatch/internal/game/stu/schema"
)

// Usage says how an instance sits in its asset.
type Usage uint8

// The usages.
const (
	Root Usage = iota
	Embed
	EmbedArray
	Inline
	InlineArray
	HashMapValue
)

// AssetRef is a reference to another resource: its GUID and the padding word the asset keeps beside it.
type AssetRef struct {
	GUID    uint64
	Padding uint64
}

// Struct is a fixed-size value type (a vector, a colour, a UUID, a matrix): its type name and its raw bytes.
type Struct struct {
	Type string
	Raw  []byte
}

// EnumValue is a field of an enum type.
type EnumValue struct {
	Type  string
	Value int64
}

// MapEntry is one entry of a hash map field.
type MapEntry struct {
	Key   uint64
	Value *Instance
}

// HashMap is a hash map field in the order the asset lists it.
type HashMap []MapEntry

// Instance is a typed record of an asset.
type Instance struct {
	Hash   uint32
	Class  *schema.Class // nil when the registry does not know the hash
	Usage  Usage
	Index  int // its place in the asset's instance table, -1 for an inline instance
	Fields map[uint32]any
	Order  []uint32 // the field hashes in the order the asset wrote them
}

// Diag is something the reader could not read.
type Diag struct {
	Instance int
	Class    string
	Field    uint32
	Message  string
}

func (d Diag) String() string {
	return fmt.Sprintf("instance %d (%s) field %08X: %s", d.Instance, d.Class, d.Field, d.Message)
}

// Doc is a decoded asset.
type Doc struct {
	Instances []*Instance
	Diags     []Diag
	Checksum  uint64 // CRC-64 of the header: the key of the asset references

	reg  *schema.Registry
	data *buffer
	dyn  *buffer
	bags [][]fieldInfo
	cur  int // the instance being read, for diagnostics
}

type fieldInfo struct {
	hash uint32
	size int32
}

// ErrFormat is an asset the reader cannot make sense of at all.
var ErrFormat = errors.New("stu")

// buffer is a byte slice with a position; a read past its end sets bad and gives zeros.
type buffer struct {
	b   []byte
	pos int
	bad bool
}

func (r *buffer) take(n int) []byte {
	if n < 0 || r.pos < 0 || r.pos+n > len(r.b) {
		r.bad = true
		r.pos += n
		return make([]byte, max(n, 0)&0xFFFF)
	}
	out := r.b[r.pos : r.pos+n]
	r.pos += n
	return out
}

func (r *buffer) u8() uint8   { return r.take(1)[0] }
func (r *buffer) u16() uint16 { return binary.LittleEndian.Uint16(r.take(2)) }
func (r *buffer) u32() uint32 { return binary.LittleEndian.Uint32(r.take(4)) }
func (r *buffer) u64() uint64 { return binary.LittleEndian.Uint64(r.take(8)) }
func (r *buffer) i32() int32  { return int32(r.u32()) }
func (r *buffer) i64() int64  { return int64(r.u64()) }

var crcTable = func() (t [256]uint64) {
	const poly = 0x95AC9329AC4BC9B5
	for i := range t {
		c := uint64(i)
		for range 8 {
			if c&1 != 0 {
				c = c>>1 ^ poly
			} else {
				c >>= 1
			}
		}
		t[i] = c
	}
	return t
}()

// crc64 is the checksum the asset references are keyed with (reflected, seed all ones, inverted).
func crc64(b []byte) uint64 {
	crc := uint64(0)
	for _, x := range b {
		crc = crc>>8 ^ crcTable[byte(crc)^x]
	}
	return ^crc
}

func swap(v uint64, a, b int) uint64 {
	x, y := uint(a*8), uint(b*8)
	ba, bb := v>>x&0xFF, v>>y&0xFF
	v &^= 0xFF<<x | 0xFF<<y
	return v | bb<<x | ba<<y
}

func deobfuscate(checksum uint64, field uint32, guid uint64) uint64 {
	if guid == 0 {
		return 0
	}
	f := uint64(field)
	guid ^= f | f<<32 ^ checksum
	return swap(swap(swap(swap(guid, 0, 3), 7, 1), 2, 6), 4, 5)
}

// AssetGUID is the GUID an asset reference field holds as stored (raw) in an STUv2 blob whose first 36 bytes are header: the
// reference is keyed with the header's checksum and the field's hash, as Decode reads it. For a reader that walks a blob
// itself (package props).
func AssetGUID(header []byte, field uint32, raw uint64) uint64 {
	if len(header) < 36 {
		return 0
	}
	return deobfuscate(crc64(header[:36]), field, raw)
}

// Decode reads an asset with the registry's types.
func Decode(raw []byte, reg *schema.Registry) (*Doc, error) {
	if len(raw) < 36 {
		return nil, fmt.Errorf("%w: %d bytes is shorter than a header", ErrFormat, len(raw))
	}
	if string(raw[:4]) == "STUD" || binary.LittleEndian.Uint32(raw) == 0x44555453 {
		return nil, fmt.Errorf("%w: version 1 assets are not read", ErrFormat)
	}
	d := &Doc{reg: reg, Checksum: crc64(raw[:36])}
	le := binary.LittleEndian
	instCount, instOff := int(int32(le.Uint32(raw[0:]))), int(int32(le.Uint32(raw[4:])))
	bagCount, bagsOff := int(int32(le.Uint32(raw[16:]))), int(int32(le.Uint32(raw[20:])))
	dynSize, dynOff, dataOff := int(int32(le.Uint32(raw[24:]))), int(int32(le.Uint32(raw[28:]))), int(int32(le.Uint32(raw[32:])))
	inRange := func(off, n int) bool { return off >= 0 && n >= 0 && off+n <= len(raw) }
	if !inRange(instOff, instCount*16) || !inRange(bagsOff, bagCount*8) || dataOff < 0 || dataOff > len(raw) || !inRange(dynOff, dynSize) {
		return nil, fmt.Errorf("%w: header tables run past the asset", ErrFormat)
	}
	for i := range bagCount {
		count, off := int(int32(le.Uint32(raw[bagsOff+8*i:]))), int(int32(le.Uint32(raw[bagsOff+8*i+4:])))
		if !inRange(off, count*8) {
			return nil, fmt.Errorf("%w: field bag %d runs past the asset", ErrFormat, i)
		}
		bag := make([]fieldInfo, count)
		for j := range bag {
			bag[j] = fieldInfo{hash: le.Uint32(raw[off+8*j:]), size: int32(le.Uint32(raw[off+8*j+4:]))}
		}
		d.bags = append(d.bags, bag)
	}
	d.dyn = &buffer{b: raw[dynOff : dynOff+dynSize]}
	d.data = &buffer{b: raw[dataOff:]}
	type info struct {
		hash uint32
		size int
	}
	infos := make([]info, instCount)
	d.Instances = make([]*Instance, instCount)
	for i := range infos {
		at := instOff + 16*i
		infos[i] = info{hash: le.Uint32(raw[at:]), size: int(int32(le.Uint32(raw[at+12:])))}
		class, _ := reg.ByHash(infos[i].hash)
		d.Instances[i] = &Instance{Hash: infos[i].hash, Class: class, Index: i, Fields: map[uint32]any{}}
	}
	for i, in := range infos {
		start := d.data.pos
		d.cur = i
		if inst := d.Instances[i]; inst.Class != nil {
			d.readBody(inst)
		}
		d.data.pos = start + in.size
	}
	return d, nil
}

func (d *Doc) diag(field uint32, format string, args ...any) {
	class := ""
	if d.cur >= 0 && d.cur < len(d.Instances) && d.Instances[d.cur].Class != nil {
		class = d.Instances[d.cur].Class.Name
	}
	if len(d.Diags) < 1000 {
		d.Diags = append(d.Diags, Diag{Instance: d.cur, Class: class, Field: field, Message: fmt.Sprintf(format, args...)})
	}
}

// readBody reads an instance's fields from the data buffer at its position: a field bag index, then each field of the
// bag prefixed by its size when the bag says 0.
func (d *Doc) readBody(inst *Instance) {
	bagIdx := d.data.i32()
	if bagIdx == -1 || d.data.bad {
		return
	}
	if int(bagIdx) < 0 || int(bagIdx) >= len(d.bags) {
		d.diag(0, "field bag %d out of range", bagIdx)
		return
	}
	for _, fi := range d.bags[bagIdx] {
		size := int(fi.size)
		if fi.size == 0 {
			size = int(d.data.i32())
		}
		start := d.data.pos
		if f, ok := d.reg.Field(inst.Class, fi.hash); ok {
			if v, ok := d.readField(f, fi); ok {
				if _, seen := inst.Fields[fi.hash]; !seen {
					inst.Order = append(inst.Order, fi.hash)
				}
				inst.Fields[fi.hash] = v
			}
		}
		d.data.pos = start + size
	}
}

// width is the byte size of a fixed-size value type, 0 for another kind of type.
func structSize(t string) int {
	switch t {
	case "teVec2", "teStructuredDataDateAndTime":
		return 8
	case "teVec3", "teColorRGB":
		return 12
	case "teVec3A", "teVec4", "teColorRGBA", "teQuat", "teUUID", "DBID":
		return 16
	case "teEntityID":
		return 4
	case "teMtx43A":
		return 64
	}
	return 0
}

type kind uint8

const (
	kUnknown kind = iota
	kU8
	kS8
	kU16
	kS16
	kU32
	kS32
	kU64
	kS64
	kF32
	kF64
	kString
	kStruct
	kEnum
	kAsset
	kMap
	kInstance
)

func (d *Doc) kindOf(t string) (kind, int) {
	switch t {
	case "byte", "bool":
		return kU8, 1
	case "sbyte":
		return kS8, 1
	case "ushort":
		return kU16, 2
	case "short":
		return kS16, 2
	case "uint":
		return kU32, 4
	case "int":
		return kS32, 4
	case "ulong":
		return kU64, 8
	case "long":
		return kS64, 8
	case "float":
		return kF32, 4
	case "double":
		return kF64, 8
	case "teString":
		return kString, 0
	}
	if n := structSize(t); n > 0 {
		return kStruct, n
	}
	if len(t) > 24 && t[:24] == "teStructuredDataAssetRef" {
		return kAsset, 8
	}
	if len(t) > 23 && t[:23] == "teStructuredDataHashMap" {
		return kMap, 0
	}
	if e, ok := d.reg.Enum(t); ok {
		if e.Base == "byte" {
			return kEnum, 1
		}
		return kEnum, 4
	}
	if t == "STUInstance" {
		return kInstance, 0
	}
	if _, ok := d.reg.ByName(t); ok {
		return kInstance, 0
	}
	return kUnknown, 0
}

func scalar(r *buffer, k kind) any {
	switch k {
	case kU8:
		return uint64(r.u8())
	case kS8:
		return int64(int8(r.u8()))
	case kU16:
		return uint64(r.u16())
	case kS16:
		return int64(int16(r.u16()))
	case kU32:
		return uint64(r.u32())
	case kS32:
		return int64(r.i32())
	case kU64:
		return r.u64()
	case kS64:
		return r.i64()
	case kF32:
		return math.Float32frombits(r.u32())
	case kF64:
		return math.Float64frombits(r.u64())
	}
	return nil
}

// readString reads a string whose info (size, checksum, offset) sits at the buffer's position.
func (d *Doc) readStringInfo(r *buffer) string {
	size := int(r.i32())
	if size == 0 {
		return ""
	}
	r.u32()
	off := int(r.i64())
	if off < 0 || size < 0 || off+size > len(r.b) {
		d.diag(0, "string runs past the dynamic data")
		return ""
	}
	return string(r.b[off : off+size])
}

// readField reads the value of a field whose data starts at the data buffer's position.
func (d *Doc) readField(f schema.Field, fi fieldInfo) (any, bool) {
	k, width := d.kindOf(f.Type)
	if k == kUnknown {
		d.diag(f.Hash, "field %s has the type %q, which is not known", f.Name, f.Type)
		return nil, false
	}
	if f.Array {
		return d.readArray(f, fi, k, width)
	}
	switch k {
	case kString:
		off := int(d.data.i32())
		if off == -1 {
			return nil, true
		}
		d.dyn.pos = off
		return d.readStringInfo(d.dyn), true
	case kStruct:
		return Struct{Type: f.Type, Raw: append([]byte(nil), d.data.take(width)...)}, true
	case kEnum:
		return d.enumValue(f.Type, scalar(d.data, map[int]kind{1: kU8, 4: kS32}[width])), true
	case kAsset:
		g := d.data.u64()
		return AssetRef{GUID: deobfuscate(d.Checksum, f.Hash, g), Padding: ^uint64(0)}, true
	case kMap:
		return d.readMap(), true
	case kInstance:
		return d.readInstanceField(f)
	}
	return scalar(d.data, k), true
}

func (d *Doc) enumValue(t string, v any) EnumValue {
	switch x := v.(type) {
	case int64:
		return EnumValue{Type: t, Value: x}
	case uint64:
		return EnumValue{Type: t, Value: int64(x)}
	}
	return EnumValue{Type: t}
}

func (d *Doc) readInstanceField(f schema.Field) (any, bool) {
	switch f.Reader {
	case schema.Embedded:
		idx := int(d.data.i32())
		if idx == -1 {
			return nil, true
		}
		if idx < 0 || idx >= len(d.Instances) {
			d.diag(f.Hash, "embedded instance %d out of range", idx)
			return nil, false
		}
		d.Instances[idx].Usage = Embed
		return d.Instances[idx], true
	case schema.Inline:
		return d.readInline(f.Type, Inline), true
	}
	return d.readInline(f.Type, Inline), true // an STU class with the default reader is written in place
}

// readInline reads an instance written in place, of the declared class.
func (d *Doc) readInline(class string, usage Usage) *Instance {
	c, ok := d.reg.ByName(class)
	inst := &Instance{Index: -1, Usage: usage, Fields: map[uint32]any{}}
	if !ok {
		d.diag(0, "inline instance of unknown class %q", class)
		return inst
	}
	inst.Class, inst.Hash = c, c.Hash
	d.readBody(inst)
	return inst
}

func (d *Doc) readMap() any {
	off := int(d.data.i32())
	if off == -1 {
		return nil
	}
	r := d.dyn
	r.pos = off
	n := int(r.i32())
	if n == 0 {
		return nil
	}
	r.u32()
	keysAt, dataAt := int(r.i64()), int(r.i64())
	r.pos = keysAt
	if n < 0 || n > 1<<20 {
		d.diag(0, "hash map of %d entries", n)
		return nil
	}
	counts := make([]uint32, n)
	for i := range counts {
		counts[i] = r.u32()
	}
	size := int(counts[n-1])
	r.pos = dataAt
	var out HashMap
	for range size {
		key := r.u64()
		value := int(int32(r.u64()))
		switch {
		case value == -1:
			out = append(out, MapEntry{Key: key})
		case value >= 0 && value < len(d.Instances):
			d.Instances[value].Usage = HashMapValue
			out = append(out, MapEntry{Key: key, Value: d.Instances[value]})
		default:
			d.diag(0, "hash map value %d out of range", value)
		}
		if r.bad {
			break
		}
	}
	return out
}

// readArray reads an array field. A field of size 0 is an array of inline instances written in the data buffer;
// any other array is an offset into the dynamic data, which holds a count, a word and the offset of the elements.
func (d *Doc) readArray(f schema.Field, fi fieldInfo, k kind, width int) (any, bool) {
	if fi.size == 0 || f.Reader == schema.Inline {
		n := int(d.data.i32())
		if n == 0 {
			return nil, true
		}
		if n < 0 || n > 1<<20 {
			d.diag(f.Hash, "array of %d inline instances", n)
			return nil, false
		}
		out := make([]any, n)
		for i := range out {
			if k == kInstance {
				out[i] = d.readInline(f.Type, InlineArray)
			}
			if d.data.bad {
				break
			}
		}
		return out, true
	}
	off := int(d.data.i32())
	if off == -1 {
		return nil, true
	}
	r := d.dyn
	r.pos = off
	n := int(r.i32())
	if n == 0 {
		return nil, true
	}
	r.u32()
	at := int(r.i64())
	if n < 0 || n > 1<<22 || at < 0 || at > len(r.b) {
		d.diag(f.Hash, "array of %d elements at %d", n, at)
		return nil, false
	}
	r.pos = at
	out := make([]any, n)
	for i := range out {
		switch k {
		case kString:
			textAt := int(r.i64())
			r.i64() // mutability
			save := r.pos
			r.pos = textAt
			out[i] = d.readStringInfo(r)
			r.pos = save
		case kStruct:
			out[i] = Struct{Type: f.Type, Raw: append([]byte(nil), r.take(width)...)}
		case kEnum:
			out[i] = d.enumValue(f.Type, scalar(r, map[int]kind{1: kU8, 4: kS32}[width]))
		case kAsset:
			pad := r.u64()
			g := r.u64()
			out[i] = AssetRef{GUID: deobfuscate(d.Checksum, f.Hash, g), Padding: pad}
		case kInstance:
			idx := int(r.i32())
			r.i32()
			switch {
			case idx == -1:
				out[i] = nil
			case idx >= 0 && idx < len(d.Instances):
				d.Instances[idx].Usage = EmbedArray
				out[i] = d.Instances[idx]
			default:
				d.diag(f.Hash, "embedded array instance %d out of range", idx)
			}
		default:
			out[i] = scalar(r, k)
		}
		if r.bad {
			d.diag(f.Hash, "array runs past the dynamic data")
			return out[:i], true
		}
	}
	return out, true
}
