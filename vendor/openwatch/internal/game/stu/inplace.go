// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package stu

import (
	"encoding/binary"
	"fmt"

	"openwatch/internal/game/stu/schema"
)

// InPlaceClass is the class hash of the root instance of an in-place blob, false for a blob too short to say.
func InPlaceClass(blob []byte) (uint32, bool) {
	if len(blob) < 12 || string(blob[:4]) != InPlaceMagic {
		return 0, false
	}
	at := int(binary.LittleEndian.Uint32(blob[8:]))
	if at < 0 || at+4 > len(blob) {
		return 0, false
	}
	return binary.LittleEndian.Uint32(blob[at:]), true
}

// InPlaceMagic starts an instance written in place: the component instance data of a map placeable ("DUTS").
const InPlaceMagic = "DUTS"

// DecodeInPlace reads an instance written in place, as a map's entity chunk holds a placeable's component instance data:
// "DUTS", a u32 version, a u32 offset of the root instance, then the instances laid out as the client holds them, each
// field at its schema offset. An instance written on its own starts with its class hash; an asset reference is 16 bytes
// with the GUID in its second half; an array is the u64 offset of {u64 count, u64 offset} (0: none), its elements in place (an inline class, a
// value) or the u64 offsets of instances; a single embedded instance is the u64 offset of it; a string is the u64 offset of
// its info {i32 size, u32 checksum, i64 offset of the bytes} (0 or 0xFFFFFFFF: none), the info a standalone asset's strings
// have (readStringInfo). Offsets count from the blob's start. Hash maps and arrays of strings are not read: ReadInPlace says
// which fields were left out.
func DecodeInPlace(blob []byte, reg *schema.Registry) (*Instance, error) {
	root, _, err := ReadInPlace(blob, reg)
	return root, err
}

// ReadInPlace is DecodeInPlace with what it could not read: a field of a kind it does not read, a field or a string past the
// blob, an instance of a class the registry does not know (Diag.Class its hash), an instance held past the depth or count
// bound. A field left out is absent from its instance's Fields, so a reader that fills it with its default can tell it was not
// read.
func ReadInPlace(blob []byte, reg *schema.Registry) (*Instance, []Diag, error) {
	if len(blob) < 12 || string(blob[:4]) != InPlaceMagic {
		return nil, nil, fmt.Errorf("%w: no in-place instance", ErrFormat)
	}
	p := &inPlace{blob: blob, doc: &Doc{reg: reg}, reading: map[int]bool{}}
	root := p.embedded(int(binary.LittleEndian.Uint32(blob[8:])), 0)
	if root == nil {
		return nil, nil, fmt.Errorf("%w: the in-place root runs past its blob", ErrFormat)
	}
	return root, p.diags, nil
}

type inPlace struct {
	blob    []byte
	doc     *Doc
	reading map[int]bool // the instances being read, by offset: an instance that holds itself is not read again
	read    int          // instances read, bounded by maxInPlaceInstances
	diags   []Diag       // what was not read (ReadInPlace)
}

// leftOut records a field of an instance that was not read and why.
func (p *inPlace) leftOut(c *schema.Class, f schema.Field, why string) {
	p.diags = append(p.diags, Diag{Instance: -1, Class: c.Name, Field: f.Hash, Message: fmt.Sprintf("%s (%s): %s", f.Name, f.Type, why)})
}

// maxInPlaceInstances bounds the instances one blob gives (a damaged offset table must not make a reader run long).
const maxInPlaceInstances = 1 << 16

// maxInPlaceDepth bounds the instances an in-place instance holds within one another.
const maxInPlaceDepth = 32

func (p *inPlace) fits(at, n int) bool { return at >= 0 && n >= 0 && at+n <= len(p.blob) }

func (p *inPlace) u64(at int) uint64 {
	if !p.fits(at, 8) {
		return 0
	}
	return binary.LittleEndian.Uint64(p.blob[at:])
}

// embedded is an instance written on its own at an offset: its class is the hash at its start.
func (p *inPlace) embedded(at, depth int) *Instance {
	if p.reading[at] {
		return nil // an instance that holds itself
	}
	if !p.fits(at, 4) || depth > maxInPlaceDepth || p.read >= maxInPlaceInstances {
		p.diags = append(p.diags, Diag{Instance: -1, Message: fmt.Sprintf("an instance at %#x is past the blob or past the depth or instance bound", at)})
		return nil
	}
	p.reading[at] = true
	defer delete(p.reading, at)
	hash := binary.LittleEndian.Uint32(p.blob[at:])
	c, _ := p.doc.reg.ByHash(hash)
	return p.instance(at, c, hash, Embed, depth)
}

// instance reads the fields of a class's instance at an offset.
func (p *inPlace) instance(at int, c *schema.Class, hash uint32, usage Usage, depth int) *Instance {
	inst := &Instance{Hash: hash, Class: c, Usage: usage, Index: -1, Fields: map[uint32]any{}}
	p.read++
	switch {
	case c == nil:
		p.diags = append(p.diags, Diag{Instance: -1, Class: fmt.Sprintf("%08X", hash), Message: "a class the registry does not know"})
		return inst
	case depth > maxInPlaceDepth || p.read > maxInPlaceInstances:
		p.diags = append(p.diags, Diag{Instance: -1, Class: c.Name, Message: "held past the depth or instance bound"})
		return inst
	}
	for _, f := range p.doc.reg.Fields(c) {
		v, ok, why := p.field(at+int(f.Offset), f, depth)
		if !ok {
			p.leftOut(c, f, why)
			continue
		}
		inst.Fields[f.Hash] = v
		inst.Order = append(inst.Order, f.Hash)
	}
	return inst
}

// field is a field's value at its place; false and the reason for a kind this reader does not read or a place past the blob.
func (p *inPlace) field(at int, f schema.Field, depth int) (any, bool, string) {
	k, width := p.doc.kindOf(f.Type)
	if f.Array {
		if !p.fits(at, 8) {
			return nil, false, "past the blob"
		}
		header := int(p.u64(at))
		if header == 0 {
			return nil, true, ""
		}
		count, first := int(p.u64(header)), int(p.u64(header+8))
		if !p.fits(header, 16) || count < 0 || count > 1<<20 {
			return nil, false, "its list header is past the blob"
		}
		if count == 0 {
			return nil, true, ""
		}
		stride := width
		switch k {
		case kAsset:
			stride = 16
		case kInstance:
			stride = 8
			if f.Reader != schema.Embedded {
				c, ok := p.doc.reg.ByName(f.Type)
				if !ok {
					return nil, false, "an inline class the registry does not know"
				}
				stride = int(c.Size)
			}
		case kString:
			return nil, false, "an array of strings is not read"
		case kMap:
			return nil, false, "a hash map is not read"
		case kUnknown:
			return nil, false, "a type the reader does not know"
		}
		if stride <= 0 || !p.fits(first, count*stride) {
			return nil, false, "its elements run past the blob"
		}
		out := make([]any, count)
		for i := range out {
			out[i] = p.value(first+i*stride, f, k, width, depth, true)
		}
		return out, true, ""
	}
	switch k {
	case kMap:
		return nil, false, "a hash map is not read"
	case kUnknown:
		return nil, false, "a type the reader does not know"
	case kString:
		return p.text(at)
	case kAsset:
		width = 16
	case kInstance:
		width = 8
		if f.Reader != schema.Embedded {
			width = 1
		}
	}
	if !p.fits(at, width) {
		return nil, false, "past the blob"
	}
	return p.value(at, f, k, width, depth, false), true, ""
}

// text is the string whose info's offset is at at: nil for none (0 or 0xFFFFFFFF), false and the reason when the info or its
// bytes run past the blob.
func (p *inPlace) text(at int) (any, bool, string) {
	if !p.fits(at, 8) {
		return nil, false, "past the blob"
	}
	info := p.u64(at)
	if info == 0 || info == noInPlaceOffset || info == ^uint64(0) {
		return nil, true, ""
	}
	if info > uint64(len(p.blob)) || !p.fits(int(info), 16) {
		return nil, false, "its string info is past the blob"
	}
	size, bytes := int(int32(binary.LittleEndian.Uint32(p.blob[info:]))), p.u64(int(info)+8)
	if size == 0 {
		return "", true, ""
	}
	if size < 0 || bytes > uint64(len(p.blob)) || !p.fits(int(bytes), size) {
		return nil, false, "its bytes run past the blob"
	}
	return string(p.blob[bytes : int(bytes)+size]), true, ""
}

// noInPlaceOffset is the offset of an embedded instance or a string field that holds none (as 0 is).
const noInPlaceOffset = 0xFFFFFFFF

// value is one value of a field's type at its place.
func (p *inPlace) value(at int, f schema.Field, k kind, width, depth int, inArray bool) any {
	switch k {
	case kAsset:
		return AssetRef{GUID: p.u64(at + 8), Padding: p.u64(at)}
	case kStruct:
		return Struct{Type: f.Type, Raw: append([]byte(nil), p.blob[at:at+width]...)}
	case kEnum:
		r := &buffer{b: p.blob, pos: at}
		return p.doc.enumValue(f.Type, scalar(r, map[int]kind{1: kU8, 4: kS32}[width]))
	case kInstance:
		if f.Reader == schema.Embedded {
			off := p.u64(at)
			if off == 0 || off == noInPlaceOffset {
				return nil // none
			}
			return p.embedded(int(off), depth+1)
		}
		c, ok := p.doc.reg.ByName(f.Type)
		if !ok {
			return nil
		}
		usage := Inline
		if inArray {
			usage = InlineArray
		}
		return p.instance(at, c, c.Hash, usage, depth+1)
	}
	r := &buffer{b: p.blob, pos: at}
	return scalar(r, k)
}
