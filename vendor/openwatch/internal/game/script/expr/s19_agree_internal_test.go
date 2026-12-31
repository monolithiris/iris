// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"reflect"
	"testing"
)

// Catches: 's int rule (client lane c22) read as a plain range: stock keeps an int whose BITS read as a float lie in
// [-1e7, 1e7] and clamps any other to +-10000000 (20000000, a tiny float pattern, stays; 0x7F000000 and -0x1000000 are
// clamped; -1, a NaN pattern, is clamped to itself), and a list over 1000 items keeps its first 1000.
func TestTheWorkshopBoundsReadAnIntsBitsAsAFloat(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, want int }{{20000000, 20000000}, {0x7F000000, 10000000}, {-1, -1}, {-0x1000000, -10000000}, {0, 0}} {
		if got := workshopBounded(c.in); got != c.want {
			t.Errorf("%d: got %#v, want %d", c.in, got, c.want)
		}
	}
	long := make(Array, 1001)
	if got := workshopBounded(long).(Array); len(got) != 1000 {
		t.Errorf("list: %d items, want 1000", len(got))
	}
}

// Catches: an empty list parameter of STUConfigVarGetCGLogicValue left empty under a range that leaves out 0. (client lane
// c22) appends one item, the float 0 clamped; a range holding 0 keeps it empty.
func TestAnEmptyWorkshopListGetsTheClampedZeroOutsideItsRange(t *testing.T) {
	t.Parallel()
	if got, want := clampParameter(Array{}, 2, 5, true), (Array{2.0}); !reflect.DeepEqual(got, want) {
		t.Errorf("range 2..5: got %#v, want %#v", got, want)
	}
	if got, want := clampParameter(Array{}, -1, 5, true), (Array{}); !reflect.DeepEqual(got, want) {
		t.Errorf("range -1..5: got %#v, want %#v", got, want)
	}
}
