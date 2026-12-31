// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// Catches: the frame reader without the "struct" field kind (a stat id and its f32, world.StatPair) the writer has had since
// the Retribution board stats (component 64 fields 0-4): every Retribution run of the end-to-end check failed frame_readable on
// "component 64 field 0: a field of kind "struct"". A component 64 written with its five pairs reads back as written.
func TestAStructFieldReadsBackAsItsStatPair(t *testing.T) {
	pairs := []any{world.StatPair{Stat: 0x0860000000000123, Value: 7}, world.StatPair{Stat: 0x0860000000000456, Value: 0.5},
		world.StatPair{}, world.StatPair{Stat: 1, Value: -2}, world.StatPair{Stat: 0x0860000000000789, Value: 1250}}
	out := world.NewRecord(0)
	if err := world.WriteComponents(out, world.Components{{Index: 64, Values: pairs}}); err != nil {
		t.Fatal(err)
	}
	data, _ := out.Bytes()
	got, err := readComponents(bits.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range pairs {
		if got[64][i] != want {
			t.Errorf("field %d: %#v, want %#v", i, got[64][i], want)
		}
	}
}
