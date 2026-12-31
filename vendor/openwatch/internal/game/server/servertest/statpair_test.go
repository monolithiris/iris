// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/world"
)

// Catches: a frame with component 64's nested stat fields (0-4, world.StatPair, which a mission's end rows send) could not be
// read: the reader had no kind "struct", and the end-to-end check failed every later frame of the Retribution run. It reads
// as world writes it: the stat as an id (a byte mask and its bytes), then the value's f32, and the field after it stays whole.
func TestAComponentStatPairReadsAsWorldWritesIt(t *testing.T) {
	t.Parallel()
	pair := world.StatPair{Stat: guidname.StatEliminations, Value: 1.5}
	record, err := world.Update(0, world.Components{{Index: 64, Values: []any{pair, nil, nil, nil, nil, uint64(0x0860000000000123)}}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := record.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	got, err := readComponents(bits.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if got[64][0] != pair {
		t.Fatalf("field 0 read as %#v, want %#v", got[64][0], pair)
	}
	if got[64][5] != uint64(0x0860000000000123) {
		t.Fatalf("field 5 after it read as %#v", got[64][5])
	}
}
