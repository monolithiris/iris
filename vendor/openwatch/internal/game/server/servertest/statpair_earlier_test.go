// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// Component 64's nested StatPair is an ID byte mask followed by an f32, without
// an inner field mask. The literal fixture also catches a misaligned next field.
func TestAStatsPairReadsWithoutLosingTheNextField(t *testing.T) {
	r := bits.NewReader([]byte{0xC1, 0x25, 0x60, 0x08, 0x00, 0x00, 0xC0, 0x3F, 0x78, 0x56, 0x34, 0x12})
	value, err := readField(r, "struct")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := value.(world.StatPair); !ok || got.Stat != 0x0860000000000025 || got.Value != 1.5 {
		t.Fatalf("nested stat = %#v", value)
	}
	if got := r.Bits(32); got != 0x12345678 || r.Err() != nil {
		t.Fatalf("field after nested stat = %X, error %v", got, r.Err())
	}
}
