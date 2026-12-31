// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import "testing"

// Catches: STUStatescriptActionRandomSelectByWeight departing from stock slot 9, which sums the weights unclamped (a negative weight lowers the
// running sum) and follows the first entry whose running sum is above the draw, or none. The old handler clamped negative
// weights to 0 and fell back to the last entry.
func TestWeightedPickFollowsStockRunningSum(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		weights []float64
		draw    float64
		want    int
	}{
		{"first share", []float64{1, 3}, 0.5, 0},
		{"second share", []float64{1, 3}, 1, 1},
		{"negative weight shifts the next share", []float64{-1, 1, 1}, 0.5, 2},
		{"negative first, zero sum: none", []float64{-3, 3}, 0, -1},
		{"draw at the sum: none", []float64{1, 1}, 2, -1},
		{"no entries", nil, 0, -1},
	}
	for _, c := range cases {
		if got := weightedPick(c.weights, c.draw); got != c.want {
			t.Fatalf("%s: pick = %d, want %d", c.name, got, c.want)
		}
	}
}
