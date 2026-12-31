// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// Round 48 (presentation; docs/RETRIBUTION.md): each test fails without its fix.

// gmpField is one of component 64's replicated fields as the client's field records hold it (the, 45 records of
// 0x38 bytes from: +0x10 the type, +0x18 the flags, 0x10 owner-only; +0x20 the packing word, 2 packed). Kinds:
// "pair" is the nested type (descriptor: a u64 packed, an f32, read one after the other with no mask of their
// own, case 4), "packed" a u64 the wire reader takes as a mask byte and its bytes, the rest raw.
type gmpField struct {
	kind      string
	ownerOnly bool
}

func clientGMPStats() []gmpField {
	var out []gmpField
	add := func(n int, kind string, owner bool) {
		for range n {
			out = append(out, gmpField{kind, owner})
		}
	}
	add(5, "pair", false)   // +0x78 +0xB8, type, flags 0
	add(14, "packed", true) // +0xC8 +0x130, type, flags 0x10, packing 2
	add(16, "f32", true)    // +0x138 +0x174, type, flags 0x10
	add(1, "u16", false)    // +0x178, type
	add(1, "u8", false)     // +0x17A, type (the On Fire flag)
	add(8, "u8", true)      // +0x17B +0x182, type, flags 0x10
	return out
}

// testFields are the other components a player entity's records carry, as package world writes them (components.go).
var testFields = map[int][]string{
	26: {"id"},
	29: {"dbid", "string", "u32", "s32", "s32", "s32", "s32", "s16", "s16", "s8", "u8"},
	44: {"entity", "entity", "entity"},
	65: {"id", "id", "id", "id", "id", "id", "id", "id", "id", "id", "id", "id", "id", "u8"},
	74: {"id", "s16", "s8", "u8", "u8", "s8", "u8", "u8", "u8"},
	75: {"id", "id", "id", "id", "id", "id"},
}

// readRecord reads a player entity's create (no movement, no skin) or update record built at origin 0: per component the
// values of the fields its mask names (component 64's by the client's own field records).
func readRecord(t *testing.T, rec *world.Record, create bool) map[int]map[int]any {
	t.Helper()
	raw, err := rec.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	r := bits.NewReader(raw)
	if create {
		if r.Bit() {
			t.Fatal("a placeable's create")
		}
		switch {
		case r.Bit():
			r.Bits(12)
		case r.Bit():
			r.Bits(20)
		default:
			r.Bits(32)
		}
		flags := r.Bits(8)
		if flags&(world.WithSkin|world.WithMovement) != 0 {
			t.Fatalf("create flags %#x", flags)
		}
		floats := 0
		if flags&world.WithTransform != 0 {
			floats = 7 // the position and the rotation
		}
		if flags&(world.WithTransform|world.WithScale) != 0 {
			floats += 3 // the scale
		}
		for range floats {
			r.Bits(32)
		}
	}
	byteAt := func() uint64 { return r.Bits(8) }
	packed := func() uint64 {
		mask, v := byteAt(), uint64(0)
		for k := range 8 {
			if mask>>k&1 != 0 {
				v |= byteAt() << (8 * k)
			}
		}
		return v
	}
	rawN := func(n int) uint64 {
		var v uint64
		for k := range n {
			v |= byteAt() << (8 * k)
		}
		return v
	}
	out := map[int]map[int]any{}
	for range int(r.Bits(8)) {
		index := int(r.Bits(8))
		r.Align()
		mask := make([]byte, byteAt())
		for i := range mask {
			mask[i] = byte(byteAt())
		}
		var kinds []string
		var gmp []gmpField
		if index == 64 {
			gmp = clientGMPStats()
			for _, f := range gmp {
				kinds = append(kinds, f.kind)
			}
		} else if kinds = testFields[index]; kinds == nil {
			t.Fatalf("component %d is not one a player entity carries here", index)
		}
		if len(mask) != (len(kinds)+7)/8 {
			t.Fatalf("component %d: a mask of %d bytes for %d fields", index, len(mask), len(kinds))
		}
		values := map[int]any{}
		for k, kind := range kinds {
			if mask[k>>3]>>(k&7)&1 == 0 {
				continue
			}
			switch kind {
			case "pair":
				values[k] = world.StatPair{Stat: packed(), Value: math.Float32frombits(uint32(rawN(4)))}
			case "id", "packed":
				values[k] = packed()
			case "dbid":
				values[k] = world.DBID{packed(), packed()}
			case "string":
				values[k] = string(func() []byte {
					b := make([]byte, rawN(4))
					for i := range b {
						b[i] = byte(byteAt())
					}
					return b
				}())
			case "entity", "u32", "s32", "f32":
				values[k] = rawN(4)
			case "u16", "s16":
				values[k] = rawN(2)
			default:
				values[k] = rawN(1)
			}
		}
		out[index] = values
	}
	if r.Err() != nil || r.Left() >= 8 {
		t.Fatalf("the record reads short or long: %v, %d bits left", r.Err(), r.Left())
	}
	return out
}
