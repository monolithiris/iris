// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package barred

import "testing"

func boxAreas(top, bottom float64) Areas {
	return func(from, to [3]float64) ([3]float64, bool) {
		if from[1] < bottom || to[1] > top {
			return [3]float64{}, false
		}
		return [3]float64{from[0], min(from[1], top), from[2]}, true
	}
}

func groundAt(y float64) Cast {
	return func(from, to [3]float64) ([3]float64, bool) {
		if from[1] < y || to[1] > y {
			return [3]float64{}, false
		}
		return [3]float64{from[0], y, from[2]}, true
	}
}

// Catches: the query read as "is there ground" (9146c148, 612c21ab).: plain ground is false and shortens the way, so an area
// under the ground is not reached; a drop to nothing is false above the map's height; a point alone is
// asked with from == to and no cast.
func TestTheQueryIsWhatTheWayDownReachesNotWhetherThereIsGround(t *testing.T) {
	t.Parallel()
	from, to := [3]float64{1, 3, 2}, [3]float64{1, -47, 2}
	for _, tc := range []struct {
		name     string
		areas    Areas
		cast     Cast
		from, to [3]float64
		want     bool
		outY     float64
	}{
		{"plain ground", boxAreas(-1, -5), groundAt(0), from, to, false, 0},
		{"an area over the ground", boxAreas(2, 1), groundAt(0), from, to, true, 2},
		{"no ground, an area on the way", boxAreas(-1, -5), nil, from, to, true, -1},
		{"no ground, no area", nil, nil, from, to, false, -47},
		{"a point in an area", boxAreas(4, 2), nil, from, from, true, 3},
		{"a point out of any area", boxAreas(-1, -5), nil, from, from, false, 3},
		{"from under the map's height", nil, nil, [3]float64{0, -10001, 0}, [3]float64{0, -10002, 0}, true, -10001},
		{"down past the map's height", nil, nil, [3]float64{0, -9990, 0}, [3]float64{0, -10040, 0}, true, Height},
	} {
		out, got := Query(Height, tc.areas, tc.cast, tc.from, tc.to)
		if got != tc.want || out[1] != tc.outY {
			t.Errorf("%s: %v at y %v, want %v at %v", tc.name, got, out[1], tc.want, tc.outY)
		}
	}
}
