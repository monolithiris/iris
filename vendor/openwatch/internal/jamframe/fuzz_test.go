// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package jamframe

import (
	"testing"

	"openwatch/internal/jamcipher"
)

func FuzzAnnouncement(f *testing.F) {
	f.Add([]byte{})
	f.Add(make([]byte, 64))
	f.Add([]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, data []byte) {
		if g, err := ParseAnnouncement(data); err == nil && len(g)*4 > len(data) {
			t.Fatalf("%d groups from %d bytes", len(g), len(data))
		}
	})
}

// FuzzReader feeds the frame reader any stream in any chunking: no panic, and it never holds more than it was given.
func FuzzReader(f *testing.F) {
	f.Add([]byte{0, 0, 3, 1, 2, 3}, uint8(2))
	f.Add([]byte{0xff, 0xff, 0xff, 1}, uint8(1))
	f.Fuzz(func(t *testing.T, data []byte, chunk uint8) {
		c, err := jamcipher.New(make([]byte, jamcipher.KeySize))
		if err != nil {
			t.Skip()
		}
		r := NewLimitedReader(c, 1<<16)
		step := int(chunk%16) + 1
		fed := 0
		for len(data) > 0 {
			n := min(step, len(data))
			for _, fr := range r.Feed(data[:n]) {
				if len(fr) > 1<<16 {
					t.Fatalf("a frame of %d bytes past the limit", len(fr))
				}
			}
			fed += n
			data = data[n:]
		}
		if len(r.buffer) > fed {
			t.Fatalf("holds %d bytes of %d fed", len(r.buffer), fed)
		}
	})
}
