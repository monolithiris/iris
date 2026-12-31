// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package commands

import (
	"testing"

	"openwatch/internal/bits"
)

// FuzzRead holds Read to its contract on any bytes: no panic, at most MaxCommands, and a reader that never passes its data.
func FuzzRead(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte{0x01})
	f.Add([]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff})
	f.Add([]byte{0x01, 0x40, 0, 0, 0, 0, 0, 0, 0, 5, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0})
	f.Fuzz(func(t *testing.T, data []byte) {
		r := bits.NewReader(data)
		got, err := Read(r)
		if err == nil && len(got) > MaxCommands {
			t.Fatalf("%d commands", len(got))
		}
		if r.Pos() > len(data)*8 {
			t.Fatalf("reader at %d past %d bits", r.Pos(), len(data)*8)
		}
	})
}
