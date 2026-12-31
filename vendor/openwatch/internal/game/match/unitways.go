// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"

	"openwatch/internal/game/collision"
)

// standingLayer is the objects of a match that only stand, as they stood when it was taken (each a solid with nothing but
// its shapes where they stood and the box around them): a collision overlay that reads nothing of the match afterwards and
// writes nothing at all, so any goroutine may ask it (pathWorld). Round 36 (live: ticks of 20-26 ms at the breach): a way
// search asks it millions of short rays, and each tested the box of every standing object of the map (a third of the match's CPU
// on the bench); cells holds the solids whose box meets each standingCell square of the ground.
type standingLayer struct {
	solids []solid
	cells  map[[2]int32][]int32
	always []int32 // the solids no cell holds (indexable), tested every time
}

// standingCell is the side in metres of a cell of standingLayer's index; a ray whose box meets more than standingCells cells
// tests every solid.
const (
	standingCell  = 8.0
	standingCells = 64
)

var _ collision.Overlay = (*standingLayer)(nil)
var _ collision.BoxOverlay = (*standingLayer)(nil)

// indexable reports whether a solid's box is finite and small enough for the index.
func indexable(s *solid) bool {
	for _, v := range []float64{s.low[0], s.low[2], s.high[0], s.high[2]} {
		if math.IsInf(v, 0) || math.IsNaN(v) {
			return false
		}
	}
	return int64(cellOf(s.high[0])-cellOf(s.low[0])+1)*int64(cellOf(s.high[2])-cellOf(s.low[2])+1) <= standingCells
}

func cellOf(v float64) int32 { return int32(math.Floor(v / standingCell)) }

// newStandingLayer indexes the solids by the cells their boxes meet.
func newStandingLayer(solids []solid) *standingLayer {
	l := &standingLayer{solids: solids, cells: map[[2]int32][]int32{}}
	for i, s := range solids {
		if !indexable(&s) {
			l.always = append(l.always, int32(i))
			continue
		}
		for x := cellOf(s.low[0]); x <= cellOf(s.high[0]); x++ {
			for z := cellOf(s.low[2]); z <= cellOf(s.high[2]); z++ {
				l.cells[[2]int32{x, z}] = append(l.cells[[2]int32{x, z}], int32(i))
			}
		}
	}
	return l
}

// Ray is the first face of the objects along a ray that stops the category.
func (l *standingLayer) Ray(origin, direction [3]float64, length float64, category int) (float64, collision.TriInfo, bool) {
	best, tri, found := 0.0, collision.TriInfo{}, false
	test := func(i int) {
		if s := &l.solids[i]; s.mayHit(origin, direction, length) {
			if d, t, ok := s.body.Ray(origin, direction, length, category); ok && (!found || d < best) {
				best, tri, found = d, t, true
			}
		}
	}
	x0, x1 := cellOf(min(origin[0], origin[0]+direction[0]*length)), cellOf(max(origin[0], origin[0]+direction[0]*length))
	z0, z1 := cellOf(min(origin[2], origin[2]+direction[2]*length)), cellOf(max(origin[2], origin[2]+direction[2]*length))
	if int64(x1-x0+1)*int64(z1-z0+1) > standingCells {
		for i := range l.solids {
			test(i)
		}
		return best, tri, found
	}
	for _, i := range l.always {
		test(int(i))
	}
	for x := x0; x <= x1; x++ {
		for z := z0; z <= z1; z++ {
			for _, i := range l.cells[[2]int32{x, z}] { // a solid in two cells is tested twice: the same answer
				test(int(i))
			}
		}
	}
	return best, tri, found
}

// NearBox conservatively excludes empty boxes using the same frozen bounds and
// spatial index as Ray. A positive result may still miss a particular ray.
func (l *standingLayer) NearBox(low, high [3]float64, category int) bool {
	meets := func(i int) bool {
		s := &l.solids[i]
		for k := range low {
			if s.high[k] < low[k] || s.low[k] > high[k] {
				return false
			}
		}
		for _, shape := range s.body.Shapes {
			if shape.Mask&category != 0 {
				return true
			}
		}
		return false
	}
	x0, x1, z0, z1 := cellOf(low[0]), cellOf(high[0]), cellOf(low[2]), cellOf(high[2])
	if int64(x1-x0+1)*int64(z1-z0+1) > standingCells {
		for i := range l.solids {
			if meets(i) {
				return true
			}
		}
		return false
	}
	for _, i := range l.always {
		if meets(int(i)) {
			return true
		}
	}
	for x := x0; x <= x1; x++ {
		for z := z0; z <= z1; z++ {
			for _, i := range l.cells[[2]int32{x, z}] {
				if meets(int(i)) {
					return true
				}
			}
		}
	}
	return false
}
