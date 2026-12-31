// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package world

import (
	"encoding/hex"
	"strings"
	"testing"

	"openwatch/internal/game/guidname"
)

// Component 64's nested field (StatPair) goes as its two fields one after the other: the stat as a byte mask and its
// non-zero bytes (as the component's id fields), then the value's four bytes. Field 0 of 46: a six-byte mask with bit 0.
func TestAStatPairIsAnIDAndAFloat(t *testing.T) {
	record, err := Update(0, Components{{Index: 64, Values: []any{StatPair{Stat: guidname.StatEliminations, Value: 3}}}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := record.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	if want := "06" + "010000000000" + "c1256008" + "00004040"; !strings.HasSuffix(hex.EncodeToString(got), want) {
		t.Fatalf("got %x, want it to end %s", got, want)
	}
	if _, err := Update(0, Components{{Index: 64, Values: []any{uint64(1)}}}); err == nil {
		t.Fatal("a struct field took a plain number")
	}
}
