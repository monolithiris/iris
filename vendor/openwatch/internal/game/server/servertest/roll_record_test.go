// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// A record of a rolling body carries mover.flags.roll and the roll block as the client's reader
// takes it (the third optional sub-structure, state +0xD4): the live desync log of 2026-10-29 had the owner's prediction with the
// flag (01400400) against the server's record without it (01000400) in nearly every frame of Wrecking Ball's roll. A record
// without a block leaves the flag out even when the state's flags have it.
func TestTheRollRecordCarriesTheFlagAndTheBlock(t *testing.T) {
	tick := uint32(5000)
	block := &world.RollBlock{Values: [5]float64{0.2998046875, 1, 30, 5, 0.5}, Frame: 4990, Glide: true, Other: true}
	for _, c := range []struct {
		name  string
		roll  *world.RollBlock
		flags uint32
		want  uint32
	}{
		{"rolling", block, 0x1000400, 0x1400400},
		{"rolling, frame 0", &world.RollBlock{Values: [5]float64{0.5}, Armed: true}, 0x400, 0x400400},
		{"not rolling", nil, 0x1400400, 0x1000400},
	} {
		state := &world.Movement{Position: [3]float64{1, 2, 3}, Flags: c.flags, Rolling: c.roll}
		w, err := world.MovementRecord(state, &tick)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		data, _ := w.Bytes()
		got, err := readMovementRecord(bits.NewReader(data))
		if err != nil {
			t.Fatalf("%s: read back: %v", c.name, err)
		}
		if got.Flags != c.want {
			t.Errorf("%s: flags %#x, want %#x", c.name, got.Flags, c.want)
		}
		switch {
		case c.roll == nil && got.Rolling != nil:
			t.Errorf("%s: block %+v, want none", c.name, got.Rolling)
		case c.roll != nil && (got.Rolling == nil || *got.Rolling != *c.roll):
			t.Errorf("%s: block %+v, want %+v", c.name, got.Rolling, c.roll)
		}
	}
}
