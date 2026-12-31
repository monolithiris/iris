// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// A body on a rope (Wrecking Ball's grapple, with the roll's 0x400000) carries flag 0x1000 (mover.flags.rope) and the rope block
// ; without a block the flag is left out. The w103 desync csv had the
// flag client-only in 180 rows.
func TestMovementRecordCarriesTheRopeFlagWithItsBlock(t *testing.T) {
	t.Parallel()
	frame := 100
	base := uint32(100)
	block := &world.RopeBlock{Status: 1, Length: 12.25, Rate: 0, Frames: 3}
	for _, tc := range []struct {
		name string
		rope *world.RopeBlock
		want uint32
	}{{"roped", block, world.RopeFlag}, {"no block", nil, 0}} {
		state := &world.Movement{Position: [3]float64{1, 2, 3}, Flags: 0x1400405 | world.RopeFlag, Frame: &frame, Rope: tc.rope}
		var w bits.Writer
		if err := world.WriteMovement(&w, state, 0, &base); err != nil {
			t.Fatal(err)
		}
		data, err := w.Bytes()
		if err != nil {
			t.Fatal(err)
		}
		m, err := readMovement(bits.NewReader(data))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if m.Flags&world.RopeFlag != tc.want {
			t.Fatalf("%s: flags %#x, want flag 0x1000 = %#x", tc.name, m.Flags, tc.want)
		}
		if tc.rope == nil {
			if m.Rope != nil {
				t.Fatalf("%s: a block %+v without a rope", tc.name, *m.Rope)
			}
			continue
		}
		if m.Rope == nil || *m.Rope != *tc.rope {
			t.Fatalf("%s: block %+v, want %+v", tc.name, m.Rope, *tc.rope)
		}
	}
}
