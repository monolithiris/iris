// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav_test

import "testing"

// Catches: a timed move's path that starts where the body stands or ends on the walkable voxel's floor. The paths the client
// stored for Widowmaker's pull ends on Workshop Expanse:
// the body and the point (the voxels the run's bodies and points were in) give the body's floor point one voxel over the
// walkable one, then the middle of the point's voxel over its walkable one; one point when both are in the same voxel.
func TestMantlePathMatchesTheClient(t *testing.T) {
	g := searchLibrary(t).NavigationNow(0x0800000000000C44)
	if g == nil {
		t.Fatal("no navigation for Workshop Expanse")
	}
	for _, c := range []struct {
		from, point [3]float32
		want        [][3]float32
	}{
		{[3]float32{24.0176, 0.0078, 15.1436}, [3]float32{24.1, 0, 15.4}, [][3]float32{{24.125, 0.35385, 15.125}, {24.125, 0.52478, 15.375}}},
		{[3]float32{24.0195, 0.006, 21.6}, [3]float32{24.1, 0, 21.4}, [][3]float32{{24.125, 0.35385, 21.625}, {24.125, 0.52478, 21.375}}},
		{[3]float32{24.04, 0.006, 1.9}, [3]float32{24.1, 0, 2.4}, [][3]float32{{24.125, 0.35385, 1.875}, {24.125, 0.52478, 2.375}}},
		{[3]float32{24.02, 0.005, 17.1}, [3]float32{24.1, 0, 16.9}, [][3]float32{{24.125, 0.35385, 17.125}, {24.125, 0.52478, 16.875}}},
		{[3]float32{24.0, 0.005, 25.7}, [3]float32{24.1, 0, 25.6}, [][3]float32{{24.125, 0.35385, 25.625}}},
	} {
		got, ok := g.MantlePath(c.from, c.point)
		if !ok || len(got) != len(c.want) {
			t.Fatalf("from %v to %v: %v %v, want %v", c.from, c.point, got, ok, c.want)
		}
		for i := range got {
			for k := range 3 {
				if d := got[i][k] - c.want[i][k]; d > 1e-5 || d < -1e-5 {
					t.Fatalf("from %v to %v: %v, want %v", c.from, c.point, got, c.want)
				}
			}
		}
	}
}
