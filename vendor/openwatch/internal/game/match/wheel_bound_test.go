// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import "testing"

func TestTheBoundForgetsAMessageAWindowOld(t *testing.T) {
	t.Parallel()
	var b bound
	for i, c := range []struct {
		player uint32
		now    float64
		want   bool
	}{
		{1, 10, true}, {1, 10.5, true},
		{1, 10.75, false}, // two in the window already
		{2, 10.75, true},  // another player's own bound
		{1, 11, true},     // the one at 10 is exactly a window old; the refused one does not count
		{1, 11.25, false},
	} {
		if got := b.take(c.player, c.now, 2, 1); got != c.want {
			t.Errorf("message %d, player %d at %g: taken %v, want %v", i, c.player, c.now, got, c.want)
		}
	}
}

func TestTheUsedItemIsFoundAtAnyPlaceOfTheNotice(t *testing.T) {
	t.Parallel()
	const spray, voice uint64 = 0x02500000000016A7, 0x02500000000003E1
	le := func(guid uint64) []byte {
		out := make([]byte, 8)
		for i := range out {
			out[i] = byte(guid >> (8 * i))
		}
		return out
	}
	items := []uint64{spray, 0, 0, 0, voice}
	for _, c := range []struct {
		name string
		blob []byte
		want uint64
	}{
		{"at an odd place", append([]byte{1, 2, 3}, le(spray)...), spray},
		{"seven bytes", le(spray)[:7], 0},
		{"two items, the first in the notice", append(le(voice), le(spray)...), voice},
		{"an empty slot is no item", make([]byte, 16), 0},
		{"no bytes", nil, 0},
	} {
		if got := wornItemIn(c.blob, items); got != c.want {
			t.Errorf("%s: %X, want %X", c.name, got, c.want)
		}
	}
}
