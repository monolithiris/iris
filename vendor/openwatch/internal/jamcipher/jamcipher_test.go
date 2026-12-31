// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package jamcipher

import (
	"encoding/hex"
	"testing"
)

func TestPublishedVector(t *testing.T) {
	// A published PANAMA vector, little-endian words: key and IV 00..1f (New pushes the key as both), plaintext 00..1f.
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i)
	}
	c, err := New(key)
	if err != nil {
		t.Fatal(err)
	}
	if got := hex.EncodeToString(c.Crypt(append([]byte(nil), key...))); got != "f07f5ff2ccd01a0a7d44acd6d239c2af0da1ff35275baf5dfa6e09411b79d8b9" {
		t.Fatalf("ciphertext %s", got)
	}
}
