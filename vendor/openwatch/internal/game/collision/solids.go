// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"math"

	"openwatch/internal/game/props"
)

// Solid is an out-of-world solid of a map, one closed convex piece of the chunk's collision. The mask of its triangles is the bit
// OutOfWorld alone, so that no living hero's shape collides with it: the bit is STUDominoFlags m_spectator, so they stop the
// spectator's camera. The maps' authors put them under the drops out of the playable area (61 of the 76 playable maps have
// them, 1 to 7 each; none where nothing can fall): docs/MAP-OBJECTS.md, "Kill volumes".
type Solid struct {
	Min, Max [3]float64 // the bounds of its corners
	planes   []plane    // of its faces, the normals outward
}

type plane struct {
	normal [3]float64
	offset float64
}

// over is how far in front of the plane a point is.
func (f plane) over(p [3]float64) float64 {
	return f.normal[0]*p[0] + f.normal[1]*p[1] + f.normal[2]*p[2] - f.offset
}

// solidSlack is how far (m) a point may be off a plane it lies on: the chunk's corners are float32, whose rounding a few hundred metres
// from the origin is below a millimetre.
const solidSlack = 1e-3

// Inside reports whether the point is in the solid; one on a face is.
func (s Solid) Inside(p [3]float64) bool {
	for i := range p {
		if p[i] < s.Min[i]-solidSlack || p[i] > s.Max[i]+solidSlack {
			return false
		}
	}
	for _, f := range s.planes {
		if f.over(p) > solidSlack {
			return false
		}
	}
	return true
}

// Covers reports whether the point is in or under the solid's bounds.
func (s Solid) Covers(p [3]float64) bool {
	return p[1] <= s.Max[1] && p[0] >= s.Min[0] && p[0] <= s.Max[0] && p[2] >= s.Min[2] && p[2] <= s.Max[2]
}

// Solids are the closed convex pieces the triangles make, in the order of their first triangles. Triangles that share a corner are of one
// piece. A piece that is not closed and convex is left out: the 1.74 install's 74 maps with a chunk have none.
func Solids(triangles []props.Triangle) []Solid {
	// root[i] leads to the first triangle of i's piece
	root := make([]int, len(triangles))
	find := func(i int) int {
		for root[i] != i {
			root[i] = root[root[i]]
			i = root[i]
		}
		return i
	}
	holder := map[[3]float64]int{} // a corner's first triangle
	for i, t := range triangles {
		root[i] = i
		for _, corner := range [3][3]float64{t.A, t.B, t.C} {
			first, met := holder[corner]
			if !met {
				holder[corner] = i
				continue
			}
			a, b := find(first), find(i)
			root[max(a, b)] = min(a, b)
		}
	}
	pieces := map[int][]props.Triangle{}
	for i, t := range triangles {
		pieces[find(i)] = append(pieces[find(i)], t)
	}
	var out []Solid
	for i := range triangles {
		if s, ok := solidOf(pieces[i]); ok {
			out = append(out, s)
		}
	}
	return out
}

// solidOf is the solid a piece bounds; false when it is not closed and convex.
func solidOf(piece []props.Triangle) (Solid, bool) {
	if !closed(piece) {
		return Solid{}, false
	}
	var corners [][3]float64
	seen := map[[3]float64]bool{}
	for _, t := range piece {
		for _, p := range [3][3]float64{t.A, t.B, t.C} {
			if !seen[p] {
				seen[p] = true
				corners = append(corners, p)
			}
		}
	}
	s := Solid{Min: corners[0], Max: corners[0]}
	var centre [3]float64
	for _, p := range corners {
		for i := range p {
			s.Min[i], s.Max[i] = min(s.Min[i], p[i]), max(s.Max[i], p[i])
			centre[i] += p[i] / float64(len(corners))
		}
	}
	for _, t := range piece {
		n := triangleCross(t)
		length := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])
		if length < 1e-9 {
			continue
		}
		f := plane{normal: [3]float64{n[0] / length, n[1] / length, n[2] / length}}
		f.offset = f.over(t.A)
		if f.over(centre) > 0 {
			f = plane{normal: [3]float64{-f.normal[0], -f.normal[1], -f.normal[2]}, offset: -f.offset}
		}
		for _, p := range corners {
			if f.over(p) > solidSlack {
				return Solid{}, false
			}
		}
		s.planes = append(s.planes, f)
	}
	return s, len(s.planes) >= 4
}

// closed reports whether each edge of the piece is an edge of exactly two of its triangles.
func closed(piece []props.Triangle) bool {
	uses := map[[2][3]float64]int{}
	for _, t := range piece {
		for _, edge := range [3][2][3]float64{{t.A, t.B}, {t.B, t.C}, {t.C, t.A}} {
			if back := [2][3]float64{edge[1], edge[0]}; uses[back] > 0 {
				edge = back
			}
			uses[edge]++
		}
	}
	for _, n := range uses {
		if n != 2 {
			return false
		}
	}
	return len(uses) > 0
}

// OutOfWorld is the first out-of-world solid that holds the point; none for a nil world.
func (w *World) OutOfWorld(p [3]float64) (Solid, bool) {
	for _, s := range w.Solids() {
		if s.Inside(p) {
			return s, true
		}
	}
	return Solid{}, false
}

// Solids are the map's out-of-world solids; none for a nil world.
func (w *World) Solids() []Solid {
	if w == nil {
		return nil
	}
	return w.solids
}
