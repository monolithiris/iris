// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package props

// BoxMesh is a closed box from low to high in model space, as a mesh of twelve triangles wound outward, every one with the mask. Its
// top is ground: no triangle carries the surface flag that the ground probe does not stand on.
func BoxMesh(low, high Vec, mask int) Shape {
	x0, y0, z0, x1, y1, z1 := low[0], low[1], low[2], high[0], high[1], high[2]
	corners := [][3]int32{
		{0, 2, 1}, {0, 3, 2}, // the face at z0
		{4, 5, 6}, {4, 6, 7}, // z1
		{0, 4, 7}, {0, 7, 3}, // x0
		{1, 2, 6}, {1, 6, 5}, // x1
		{0, 1, 5}, {0, 5, 4}, // y0
		{3, 6, 2}, {3, 7, 6}, // y1
	}
	s := Shape{
		Kind: Mesh, Mask: mask,
		Vertices: []Vec{{x0, y0, z0}, {x1, y0, z0}, {x1, y1, z0}, {x0, y1, z0}, {x0, y0, z1}, {x1, y0, z1}, {x1, y1, z1}, {x0, y1, z1}},
	}
	for n, c := range corners {
		s.Records = append(s.Records, Record{
			A: c[0], B: c[1], C: c[2], W0: wing(corners, n, c[0], c[1]), W1: wing(corners, n, c[1], c[2]), W2: wing(corners, n, c[2], c[0]), Mask: uint16(mask),
		})
	}
	return s
}

// wing is the far corner of the triangle across the edge a-b of triangle n: what a mesh record keeps for each of its edges.
func wing(corners [][3]int32, n int, a, b int32) int32 {
	for k, c := range corners {
		if k == n {
			continue
		}
		has := func(v int32) bool { return c[0] == v || c[1] == v || c[2] == v }
		if !has(a) || !has(b) {
			continue
		}
		for _, v := range c {
			if v != a && v != b {
				return v
			}
		}
	}
	return -1
}
