// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package animset

import (
	"math"
	"testing"
)

// The aim grid blends as the client's evaluator does: Reinhardt's barrier aim grid (9 columns by 5 rows, set 0x44
// alias 0x73 n5) at x 0 (the aim straight ahead) is column 4; y -1, 0, 1 are rows 0, 2 and (held 2^-13 short of it) the last: cells 4, 22 and 31->40; y 0.25
// is half-way from row 2 to row 3 (cells 22 and 31 at 0.5 each); a value on both axes takes a triangle, and the far one past
// the diagonal.
func TestAnAimGridBlendsItsCellsAsTheClient(t *testing.T) {
	t.Parallel()
	a := &Aim{Columns: 9, Rows: 5}
	near := func(got []AimWeight, want ...AimWeight) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("weights %v, want %v", got, want)
		}
		for k := range want {
			if got[k].Cell != want[k].Cell || math.Abs(float64(got[k].Weight-want[k].Weight)) > 1e-4 {
				t.Fatalf("weights %v, want %v", got, want)
			}
		}
	}
	near(a.Weights(0, 0), AimWeight{22, 1})
	near(a.Weights(0, -1), AimWeight{4, 1})
	near(a.Weights(0, 1), AimWeight{31, 1 - 0.99988}, AimWeight{40, 0.99988}) // held below the last row by 2^-13: row 3 to 4
	near(a.Weights(0, 0.25), AimWeight{22, 0.5}, AimWeight{31, 0.5})
	near(a.Weights(0.125, 0.25), AimWeight{22, 0}, AimWeight{23, 0.5}, AimWeight{31, 0.5})
	near(a.Weights(0.1875, 0.375), AimWeight{32, 0.5}, AimWeight{31, 0.25}, AimWeight{23, 0.25})
	near((&Aim{Columns: 1, Rows: 1}).Weights(0.7, -0.3), AimWeight{0, 1})
}
