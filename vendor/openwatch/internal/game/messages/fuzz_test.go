// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package messages_test

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/messages"
	"openwatch/internal/testutil"
)

// FuzzReadChannel reads any bytes as a message channel and as single messages: no panic, the reader stays within its data,
// and what is read cannot be larger than what was given.
func FuzzReadChannel(f *testing.F) {
	codec, err := messages.Load(testutil.DataDir(f))
	if err != nil {
		f.Fatal(err)
	}
	f.Add([]byte{})
	f.Add([]byte{0x01, 0x11})
	f.Add([]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
	f.Add([]byte{0x01, 0x10, 0, 0, 0, 0, 0x03, 0x00, 0xff, 0xff, 0xff, 0xff})
	empty, _ := codec.Empty(21604)
	if enc, err := codec.Encode(21604, empty); err == nil {
		f.Add(append([]byte{0x01, 0x10, 1, 0, 0, 0}, enc...))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		r := bits.NewReader(data)
		rel, unrel, err := codec.ReadChannel(r)
		if err == nil && len(rel)+len(unrel) > 30 {
			t.Fatalf("%d messages", len(rel)+len(unrel))
		}
		if r.Pos() > len(data)*8 {
			t.Fatalf("reader at %d past %d bits", r.Pos(), len(data)*8)
		}
		_, _, _ = codec.ReadMessage(data)
		_ = codec.TailBitsOf(data)
	})
}
