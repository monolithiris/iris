// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"math"
	"slices"
)

// solidCell is the side in metres of the x-z grid cells the fixed solids are filed by (solidCells).
const solidCell = 8.0

// solidCellsMost is the most cells a scan looks the fixed solids up in; a scan of a wider box takes every solid.
const solidCellsMost = 64

// solidCells files the fixed solids by the cells of an x-z grid their boxes meet, so that a scan of a small box (a ground ray, a
// move's reach) steps over the fixed solids its box test would leave out. A fixed solid's box never changes (solid.fixed: no
// refresh moves it), and the match's solids are only appended (addSolid), so the filing grows with them.
type solidCells struct {
	filed  int              // the solids filed: m.solids[:filed]
	cells  map[[2]int][]int // the numbers of the fixed solids whose box meets the cell, ascending
	moving []int            // the numbers of every other solid (one that moves, or a box too wide to file), ascending
	seen   []int            // the lookup that last took each solid: a solid in several cells is taken once
	lookup int
	fixed  []int   // room for a lookup's fixed solids
	free   [][]int // lists handed back (scanDone), for the next scans
}

// cellSpan is the cells a box low..high (x, z) meets; false for a box over more than solidCellsMost cells, or one with an
// infinite or missing side.
func cellSpan(lowX, lowZ, highX, highZ float64) (x0, z0, x1, z1 int, ok bool) {
	fx0, fz0 := math.Floor(lowX/solidCell), math.Floor(lowZ/solidCell)
	fx1, fz1 := math.Floor(highX/solidCell), math.Floor(highZ/solidCell)
	if !(fx0 <= fx1 && fz0 <= fz1 && fx0 > -1e9 && fz0 > -1e9 && fx1 < 1e9 && fz1 < 1e9) { // NaN fails every test
		return 0, 0, 0, 0, false
	}
	if (fx1-fx0+1)*(fz1-fz0+1) > solidCellsMost {
		return 0, 0, 0, 0, false
	}
	return int(fx0), int(fz0), int(fx1), int(fz1), true
}

// file files the solids added since the last scan.
func (c *solidCells) file(solids []solid) {
	if c.cells == nil {
		c.cells = map[[2]int][]int{}
	}
	for i := c.filed; i < len(solids); i++ {
		s := &solids[i]
		x0, z0, x1, z1, ok := cellSpan(s.low[0], s.low[2], s.high[0], s.high[2])
		if !s.fixed() || !ok {
			c.moving = append(c.moving, i)
			continue
		}
		for x := x0; x <= x1; x++ {
			for z := z0; z <= z1; z++ {
				c.cells[[2]int{x, z}] = append(c.cells[[2]int{x, z}], i)
			}
		}
	}
	c.filed = len(solids)
	if len(c.seen) < len(solids) {
		c.seen = append(c.seen, make([]int, len(solids)-len(c.seen))...)
	}
}

// scanOrder is the numbers, ascending, of the solids a scan whose box test passes only solids whose box meets low..high (x, z) must
// take: every solid that moves (a scan refreshes each), and the fixed ones filed in a cell of the box; every solid for a box over
// too many cells. A solid it leaves out is a fixed one whose box misses the box, which the scan would only have tested and passed
// over, so the scan takes the same solids in the same order. The list goes back with scanDone.
func (m *Match) scanOrder(lowX, lowZ, highX, highZ float64) []int {
	c := &m.solidCells
	var out []int
	if n := len(c.free); n > 0 {
		out, c.free = c.free[n-1][:0], c.free[:n-1]
	}
	x0, z0, x1, z1, ok := cellSpan(lowX, lowZ, highX, highZ)
	if !ok {
		for i := range m.solids {
			out = append(out, i)
		}
		return out
	}
	c.file(m.solids)
	c.lookup++
	fixed := c.fixed[:0]
	for x := x0; x <= x1; x++ {
		for z := z0; z <= z1; z++ {
			for _, i := range c.cells[[2]int{x, z}] {
				if c.seen[i] != c.lookup {
					c.seen[i] = c.lookup
					fixed = append(fixed, i)
				}
			}
		}
	}
	slices.Sort(fixed) // a solid filed in several cells comes in cell order
	c.fixed = fixed
	for a, b := fixed, c.moving; len(a) > 0 || len(b) > 0; {
		if len(b) == 0 || len(a) > 0 && a[0] < b[0] {
			out, a = append(out, a[0]), a[1:]
		} else {
			out, b = append(out, b[0]), b[1:]
		}
	}
	return out
}

// scanDone hands a scanOrder list back.
func (m *Match) scanDone(order []int) { m.solidCells.free = append(m.solidCells.free, order) }
