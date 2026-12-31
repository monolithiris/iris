// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package content

import (
	"encoding/hex"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/jamgroups"
)

// Catches: a letter where the client does not read it (43000 +0x78 {+0x0 id, u64 twice; +0x10 its 0EB; +0x18 text pairs}),
// a letter past its days sent, or the 0EB the client sends back with its OK not read as the letter's type.
func TestTheLettersAreTheClientsList(t *testing.T) {
	f := newFixture(t)
	schemas, err := readSchemas()
	if err != nil {
		t.Fatal(err)
	}
	day := int64(24 * 3600)
	cases := []struct {
		name    string
		letters []accounts.Letter
		body    string // the count, then each letter's id (16 bytes), 0EB and count of text pairs
	}{
		{"none", nil, "00000000"},
		{"a warning for abusive chat", []accounts.Letter{{ID: 7, Type: 2, Sent: int64(now)}},
			"01000000" + "0700000000000000" + "0000000000000000" + "0200000000007005" + "00000000"},
		{"a warning past its 7 days and a thanks within its 90", []accounts.Letter{
			{ID: 8, Type: 6, Sent: int64(now) - 8*day}, {ID: 9, Type: 0x10, Sent: int64(now) - 89*day}},
			"01000000" + "0900000000000000" + "0000000000000000" + "1000000000007005" + "00000000"},
		{"a type the server does not give", []accounts.Letter{{ID: 10, Type: 5, Sent: int64(now)}}, "00000000"},
	}
	for _, c := range cases {
		body, err := schemas.Encode(jamgroups.Letters, 43000, f.content.Letters(&accounts.Profile{Letters: c.letters}))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := hex.EncodeToString(body); got != c.body {
			t.Errorf("%s: 43000 %s, want %s", c.name, got, c.body)
		}
	}
	if typ, ok := LetterOf(0x0570000000000010); !ok || typ != 0x10 {
		t.Errorf("LetterOf 0EB/10: %X %v", typ, ok)
	}
	if _, ok := LetterOf(0x0DE0000000007658); ok {
		t.Error("LetterOf takes a 07C string for a letter")
	}
}
