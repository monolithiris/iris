// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

// The triangles a mesh contact looks at: the BVH query's triangle-box test.

const axisSlop = touch // the edge axes of the triangle-box test allow 5 mm

// boxEdge is what the test needs of one edge: its direction, the half of |direction x the next edge| per lane and
// the direction's lanes made positive in the two rotated orders the test multiplies them in.
type boxEdge struct {
	u, spanHalf, uz, uy V3
}

// BoxConstants is what the triangle-box test needs of the triangle alone: its normal (and that normal's lanes
// made positive) and the data of its three edges.
type BoxConstants struct {
	n, absN V3
	edges   [3]boxEdge
}

// NewBoxConstants computes them.
func NewBoxConstants(v0, v1, v2 V3) *BoxConstants {
	e0, e1, e2 := sub(v1, v0), sub(v2, v1), sub(v0, v2)
	n := cross(e0, e1)
	c := &BoxConstants{n: n, absN: absVec(n)}
	pairs := [3][2]V3{{e0, e2}, {e1, e0}, {e2, e1}}
	for i, p := range pairs {
		u := normalize(p[0])
		half := absVec(cross(u, p[1]))
		au := absVec(u)
		c.edges[i] = boxEdge{
			u:        u,
			spanHalf: V3{float32(half[0] * 0.5), float32(half[1] * 0.5), float32(half[2] * 0.5)},
			uz:       V3{au[2], au[0], au[1]},
			uy:       V3{au[1], au[2], au[0]},
		}
	}
	return c
}

// TriangleBox reports whether a triangle meets a box: the box's axes, the triangle's normal, and
// its three edges crossed with the box's axes (with 5 mm of slack). constants may be nil.
func TriangleBox(v0, v1, v2 V3, low, high [3]float64, constants *BoxConstants) bool {
	// The box may come unrounded (the sweeps' float64 boxes): the engine's sums round once, here.
	var sum, span V3
	for k := 0; k < 3; k++ {
		sum[k], span[k] = float32(low[k]+high[k]), float32(high[k]-low[k])
	}
	centre := scale(sum, 0.5)
	half := scale(span, 0.5)
	a, b, c := sub(v0, centre), sub(v1, centre), sub(v2, centre)
	for k := 0; k < 3; k++ {
		top := maxps(maxps(a[k], b[k]), c[k])
		bottom := minps(minps(a[k], b[k]), c[k])
		if maxps(bottom-half[k], zeroMinus(half[k])-top) > 0 {
			return false
		}
	}
	if constants == nil {
		constants = NewBoxConstants(v0, v1, v2)
	}
	s := dot(constants.n, a)
	if maxps(zeroMinus(s), s)-dot(constants.absN, half) > 0 {
		return false
	}
	hy, hz := V3{half[1], half[2], half[0]}, V3{half[2], half[0], half[1]}
	pairs := [3]V3{add(c, a), add(b, a), add(c, b)}
	for i, e := range constants.edges {
		centreAxes := absVec(cross(e.u, pairs[i]))
		for k := 0; k < 3; k++ {
			radius := float32(e.uz[k]*hy[k]) + float32(e.uy[k]*hz[k])
			gap := float32(float32(centreAxes[k]*0.5)-e.spanHalf[k]) - radius
			if gap > axisSlop {
				return false
			}
		}
	}
	return true
}
