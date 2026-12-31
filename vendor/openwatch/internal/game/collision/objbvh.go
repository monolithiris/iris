// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"math"
	"slices"
	"sync"

	"openwatch/internal/game/props"
)

// meshTree is a bounding-volume tree over a mesh shape's triangles, for ObjectBody.Ray: a made entity's hull mesh (the
// Retribution gunship 0x1FDA, 1,435 triangles in one mesh) was tested triangle by triangle for every ray, and a unit's settle
// search (match.standing: some 500 ground probes of 9 rays each under the hull) took a 61-72 ms tick (s51, the whole-mission
// check's worst tick at 2195). The tree gives the same hit as the plain loop: the nearest, ties to the lower triangle number.
type meshTree struct {
	nodes []meshNode
	tris  []int32 // triangle (record) numbers, leaves' ranges
}

type meshNode struct {
	lo, hi       [3]float64
	left, right  int32 // children; -1 for a leaf
	first, count int32 // a leaf's range in tris
}

const (
	meshTreeMin  = 64 // meshes with fewer triangles keep the plain loop
	meshLeafSize = 8
)

// meshTrees holds each mesh's tree, by its records' first element (a shape's slices are never changed once read).
var meshTrees sync.Map // *props.Record -> *meshTree

func treeOf(s *props.Shape) *meshTree {
	if len(s.Records) < meshTreeMin {
		return nil
	}
	key := &s.Records[0]
	if t, ok := meshTrees.Load(key); ok {
		return t.(*meshTree)
	}
	t := buildMeshTree(s)
	actual, _ := meshTrees.LoadOrStore(key, t)
	return actual.(*meshTree)
}

func buildMeshTree(s *props.Shape) *meshTree {
	n := len(s.Records)
	lo := make([][3]float64, n)
	hi := make([][3]float64, n)
	mid := make([][3]float64, n)
	tris := make([]int32, n)
	for i, r := range s.Records {
		a, b, c := vec64(s.Vertices[r.A]), vec64(s.Vertices[r.B]), vec64(s.Vertices[r.C])
		for k := 0; k < 3; k++ {
			lo[i][k] = math.Min(a[k], math.Min(b[k], c[k]))
			hi[i][k] = math.Max(a[k], math.Max(b[k], c[k]))
			mid[i][k] = (lo[i][k] + hi[i][k]) / 2
		}
		tris[i] = int32(i)
	}
	t := &meshTree{tris: tris}
	var build func(first, count int) int32
	build = func(first, count int) int32 {
		node := meshNode{left: -1, right: -1, first: int32(first), count: int32(count)}
		node.lo = [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
		node.hi = [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
		for _, i := range tris[first : first+count] {
			for k := 0; k < 3; k++ {
				node.lo[k] = math.Min(node.lo[k], lo[i][k])
				node.hi[k] = math.Max(node.hi[k], hi[i][k])
			}
		}
		at := int32(len(t.nodes))
		t.nodes = append(t.nodes, node)
		if count <= meshLeafSize {
			return at
		}
		axis := 0
		for k := 1; k < 3; k++ {
			if node.hi[k]-node.lo[k] > node.hi[axis]-node.lo[axis] {
				axis = k
			}
		}
		part := tris[first : first+count]
		slices.SortFunc(part, func(x, y int32) int {
			switch {
			case mid[x][axis] < mid[y][axis]:
				return -1
			case mid[x][axis] > mid[y][axis]:
				return 1
			}
			return int(x - y)
		})
		half := count / 2
		left := build(first, half)
		right := build(first+half, count-half)
		t.nodes[at].left, t.nodes[at].right, t.nodes[at].count = left, right, 0
		return at
	}
	build(0, n)
	return t
}

// boxRay reports whether the ray o + t d, 0 <= t <= length, meets the box (grown by a millimetre).
func boxRay(o, d [3]float64, lo, hi [3]float64, length float64) bool {
	near, far := 0.0, length
	for k := 0; k < 3; k++ {
		l, h := lo[k]-1e-3, hi[k]+1e-3
		if math.Abs(d[k]) < 1e-12 {
			if o[k] < l || o[k] > h {
				return false
			}
			continue
		}
		t1, t2 := (l-o[k])/d[k], (h-o[k])/d[k]
		if t1 > t2 {
			t1, t2 = t2, t1
		}
		near, far = math.Max(near, t1), math.Min(far, t2)
		if near > far {
			return false
		}
	}
	return true
}

// ray is the plain loop's answer through the tree: the nearest triangle within length that the category meets, ties to the
// lower number; n is -1 for none.
func (t *meshTree) ray(s *props.Shape, o, d [3]float64, length float64, category int) (best float64, n int) {
	return t.raySide(s, o, d, length, category, 0)
}

// raySide is ray with the faces met from the side rayTriangleSide takes.
func (t *meshTree) raySide(s *props.Shape, o, d [3]float64, length float64, category int, side float64) (best float64, n int) {
	best, n = math.Inf(1), -1
	stack := []int32{0}
	for len(stack) > 0 {
		node := &t.nodes[stack[len(stack)-1]]
		stack = stack[:len(stack)-1]
		if !boxRay(o, d, node.lo, node.hi, math.Min(length, best)) {
			continue
		}
		if node.left >= 0 {
			stack = append(stack, node.left, node.right)
			continue
		}
		for _, i := range t.tris[node.first : node.first+node.count] {
			r := s.Records[i]
			if int(r.Mask)&category == 0 {
				continue
			}
			if v, ok := rayTriangleSide(o, d, s.Vertices[r.A], s.Vertices[r.B], s.Vertices[r.C], side); ok && v >= 0 && v <= length &&
				(v < best || v == best && int(i) < n) {
				best, n = v, int(i)
			}
		}
	}
	return best, n
}
