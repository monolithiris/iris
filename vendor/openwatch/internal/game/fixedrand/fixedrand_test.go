// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package fixedrand

import (
	"math"
	"testing"
)

// The table the port generates is the client's: words read from the client image's table at, at the start
// the turn of the first block of 624 (read from its end down), in the middle and at the end. Catches: a generator, seed or
// order other than the client's fill.
func TestTheTableIsTheClients(t *testing.T) {
	t.Parallel()
	for index, want := range map[int]uint32{
		0: 0x9cd08d8b, 1: 0xba4625bc, 2: 0x137f3ac7, 3: 0xb74f6e34, 623: 0x56a0faa4, 624: 0xe9ba5b42, 625: 0x771e788f,
		1000: 0x2b516546, 8191: 0x3b680224, 16383: 0x0b417fac,
	} {
		if got := Word(index); got != want {
			t.Errorf("word %d = %08x, want %08x", index, got, want)
		}
	}
	if Word(Size+2) != Word(2) {
		t.Error("an index past the table does not wrap at 0x3FFF")
	}
}

// Int is the evaluator through the reader: the bounds sorted, the most included, the word modulo the
// count plus the least. Catches: an excluded most, unsorted bounds, a signed modulo.
func TestIntTakesTheWordModuloTheInclusiveCount(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ index, a, b, want int32 }{
		{0, 0, 9, int32(0x9cd08d8b % 10)},
		{0, 9, 0, int32(0x9cd08d8b % 10)},
		{1, -5, 5, int32(0xba4625bc%11) - 5},
		{2, 7, 7, 7},
	} {
		if got := Int(tc.index, tc.a, tc.b); got != tc.want {
			t.Errorf("Int(%d, %d, %d) = %d, want %d", tc.index, tc.a, tc.b, got, tc.want)
		}
	}
}

// The float table the port generates is the client's: entries read from the client image's table at, as
// their bits. Catches: a generator, seed, scale or order other than the client's fill.
func TestTheFloatTableIsTheClients(t *testing.T) {
	t.Parallel()
	for index, want := range map[int]uint32{0: 0x3f5685be, 1: 0xbefa0e63, 2: 0x3e84762e, 7: 0x3f1b4430, 1000: 0xbf1f84f2, 16383: 0xbdd00de8} {
		if got := math.Float32bits(Floats()[index]); got != want {
			t.Errorf("float %d = %08x, want %08x", index, got, want)
		}
	}
}
