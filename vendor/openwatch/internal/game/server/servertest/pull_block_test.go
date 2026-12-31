// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package servertest

import (
	"testing"

	"openwatch/internal/bits"
	"openwatch/internal/game/world"
)

// A pulled body's record carries flag 0x10 and the pull block, as the owner's
// prediction keeps both for the whole flight; without a block the flag is left out.
func TestMovementRecordCarriesThePullFlagWithItsBlock(t *testing.T) {
	t.Parallel()
	frame := 100
	base := uint32(100)
	block := &world.PullBlock{Progress: [3]float64{12.5, 0, -3.25}, Count: 7, Status: 3}
	for _, tc := range []struct {
		name string
		pull *world.PullBlock
		want uint32
	}{{"pulled", block, world.PulledFlag}, {"no block", nil, 0}} {
		state := &world.Movement{Position: [3]float64{1, 2, 3}, Flags: 0x1000408 | world.PulledFlag, Frame: &frame, Pull: tc.pull}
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
		if m.Flags&world.PulledFlag != tc.want {
			t.Fatalf("%s: flags %#x, want flag 0x10 = %#x", tc.name, m.Flags, tc.want)
		}
		if tc.pull == nil {
			if m.Pull != nil {
				t.Fatalf("%s: a block %+v without a pull", tc.name, *m.Pull)
			}
			continue
		}
		if m.Pull == nil || *m.Pull != *tc.pull {
			t.Fatalf("%s: block %+v, want %+v", tc.name, m.Pull, *tc.pull)
		}
	}
}
