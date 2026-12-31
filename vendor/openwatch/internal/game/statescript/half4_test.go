// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package statescript

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/script/expr"
)

// Catches: a four-half value (type 8, expression opcode 59's) with no wire form. The client's value reader reads tag 15
// with sub-tag 0 as type 8 and four 16-bit words, in order.
func TestAFourHalfValueGoesAsTagFifteenSubTagZero(t *testing.T) {
	var out bits.Writer
	if err := WriteValue(&out, expr.Half4{0x3C00, 0x4000, 0xBC00, 0x7BFF}); err != nil {
		t.Fatal(err)
	}
	data, err := out.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	in := bits.NewReader(data)
	if tag, sub := in.Bits(4), in.Bits(3); tag != 15 || sub != 0 {
		t.Fatalf("tag %d, sub-tag %d, want 15, 0", tag, sub)
	}
	for i, want := range []uint64{0x3C00, 0x4000, 0xBC00, 0x7BFF} {
		if got := in.Bits(16); got != want {
			t.Errorf("word %d: %#x, want %#x", i, got, want)
		}
	}
	if out.Len() != 7+64 {
		t.Errorf("%d bits, want 71", out.Len())
	}
}
