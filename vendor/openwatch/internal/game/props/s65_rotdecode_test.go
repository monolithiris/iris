// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

import (
	"math"
	"testing"
)

// A rotation key's three stored parts are centred on half their range: 0x4000 (15 bits) and 0x8000 (16 bits) read as exactly 0, as
// the stock client's Lijiang spawn door leaf frame has them (s65: its +0x300 memo is exactly a turn about one axis, 0 off it to 6
// places, where the old v/32767*2-1 read left 2.16e-5), and the full range spans [-1/sqrt 2, 1/sqrt 2).
func TestS65RotationKeyCentreReadsExactlyZero(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a, b, c uint16
		want    Quat
	}{
		{0x4000, 0x4000, 0x8000, Quat{1, 0, 0, 0}},
		{0xC000, 0x4000, 0x8000, Quat{0, 1, 0, 0}},
		{0x4000, 0xC000, 0x8000, Quat{0, 0, 1, 0}},
		{0xC000, 0xC000, 0x8000, Quat{0, 0, 0, 1}},
		// a quarter of the range off the centre: sqrt 2 / 4
		{0xC000 + 0x2000, 0xC000, 0x8000, Quat{float32(math.Sqrt2 / 4), 0, 0, float32(math.Sqrt(1 - 0.125))}},
		{0x4000, 0x4000, 0x8000 - 0x4000, Quat{float32(math.Sqrt(1 - 0.125)), 0, 0, float32(-math.Sqrt2 / 4)}},
		// the ends: -1/sqrt 2 at 0, 1/sqrt 2 one step past the top
		{0x0000, 0x4000, 0x8000, Quat{float32(math.Sqrt(0.5)), float32(-math.Sqrt(0.5)), 0, 0}},
	}
	for _, c := range cases {
		if got := unpackRotation(c.a, c.b, c.c); got != c.want {
			t.Errorf("%04X %04X %04X: %v, want %v", c.a, c.b, c.c, got, c.want)
		}
	}
}
