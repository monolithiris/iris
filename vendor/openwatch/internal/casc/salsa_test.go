// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package casc

import (
	"encoding/hex"
	"testing"
)

// Catches: every encrypted block decodes to garbage, because the Salsa20 stream is wrong.
// Oracle: the vector eSTREAM published for Salsa20/20 with a 128-bit key (set 1, vector 0).
func TestSalsa20GivesTheKnownStream(t *testing.T) {
	key := make([]byte, 16)
	key[0] = 0x80
	got, err := salsa20(make([]byte, 64), key, [8]byte{})
	if err != nil {
		t.Fatal(err)
	}
	want := "4dfa5e481da23ea09a31022050859936da52fcee218005164f267cb65f5cfd7f" +
		"2b4f97e0ff16924a52df269515110a07f9e460bc65ef95da58f740b7d1dbb0aa"
	if hex.EncodeToString(got) != want {
		t.Fatalf("stream %x", got)
	}
}
