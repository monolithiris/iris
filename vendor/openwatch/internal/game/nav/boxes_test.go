// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"math/rand/v2"
	"testing"
)

// Catches: a box missed, or one met that is not there, once the boxes are sorted into squares: on a square's edge, outside them all, with
// boxes so far apart that the squares grow, and with a box whose corners are the wrong way round.
func TestSortedBoxesHoldWhatTheListHolds(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	for _, spread := range []float32{4, 60, 3000, 200000} {
		at := func() float32 { return (random.Float32() - 0.5) * spread }
		var list []Box
		for range 40 {
			low := [3]float32{at(), at() / 20, at()}
			list = append(list, Box{low, [3]float32{low[0] + random.Float32()*9, low[1] + random.Float32()*4, low[2] + random.Float32()*9}})
		}
		list = append(list, Box{[3]float32{3, 0, 3}, [3]float32{1, 1, 1}})
		b := newBoxes(list)
		if len(b.over) > boxSquares {
			t.Errorf("spread %.0f: %d squares", spread, len(b.over))
		}
		plain := func(v Voxel) bool {
			for i, l := range b.low {
				h := b.high[i]
				if v.X >= l.X && v.X <= h.X && v.Y >= l.Y && v.Y <= h.Y && v.Z >= l.Z && v.Z <= h.Z {
					return true
				}
			}
			return false
		}
		held := 0
		check := func(v Voxel) {
			want := plain(v)
			if want {
				held++
			}
			if got := b.holds(v); got != want {
				t.Fatalf("spread %.0f: voxel %v held %v, want %v", spread, v, got, want)
			}
		}
		for i := range b.low {
			for _, c := range []Voxel{b.low[i], b.high[i]} {
				for d := range 27 {
					check(Voxel{c.X + d%3 - 1, c.Y + d/3%3 - 1, c.Z + d/9 - 1})
				}
			}
		}
		for range 20000 {
			check(VoxelOf([3]float32{at() * 1.2, at() / 20, at() * 1.2}))
		}
		if held == 0 {
			t.Errorf("spread %.0f: no voxel is held", spread)
		}
	}
	if newBoxes([]Box{{[3]float32{90, 0, 3}, [3]float32{1, 1, 40}}}).holds(VoxelOf([3]float32{50, 0.5, 20})) {
		t.Error("a box inside out along one side, alone, holds a voxel")
	}
	if (*boxes)(nil).holds(Voxel{}) {
		t.Error("no boxes hold a voxel")
	}
}
