// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package bots

import (
	"container/heap"
	"math"
)

// The ways round the walls. The live game's AI walks a route's legs on its own navigation, which the server does not
// read: the legs' straight lines between their points run through door posts and along walls. So a walk's way is found
// on the map's collision instead (FindPath): a search on a grid laid along the leg that keeps the bot's body off the
// walls (Clearance), takes a step up or down no higher than a walker's (wayStep), and costs more the nearer a wall is
// (up to wayRoom), so that the way keeps to the middle of a doorway or a corridor, the most room it has; then the way is
// pulled straight wherever the grid between two of its points keeps wayComfort from the walls, or the room the searched
// way itself kept there where that was less (a doorway's middle); then each of its corners is taken round a curve where
// the grid leaves room for one, so that a walk turns there and does not change its way at once.
const (
	wayCell     = 0.25         // metres between the grid's points
	waySide     = 6.0          // metres either side of the straight line, and past its ends, the search may go
	wayRoom     = 1.5          // the clearance from which a point costs no more than its length
	wayWeight   = 4.0          // how many times its length a point by a wall costs more than one wayRoom off them
	wayComfort  = 1.0          // the room a straightened run keeps from the walls, where the searched way had as much
	wayStep     = 0.4          // the most a way rises or falls from one point to the next
	wayFree     = 1.0          // metres from either end within which a point near a wall is still open (the ends' own places)
	wayPointMax = 40000        // points looked at, at most
	wayNudge    = 0.01         // metres a point's floor is looked for again off it, when it has none
	wayRound    = 1.0          // metres back along each leg from a corner where its curve begins, at most (and half the leg)
	wayCut      = 0.25         // the room a corner's curve may give up from what the corner itself kept (never under Clearance)
	wayArc      = math.Pi / 12 // the most a curve turns between two of its points
)

// Pather is the map's collision as a walk's way is found on it: its floor and its walls.
type Pather interface {
	Floor
	Walls
}

// wayPoint is a point of the grid: its place on the floor and how far its middle is from the nearest wall.
type wayPoint struct {
	x, y, z float64
	room    float64
	ok      bool // it has a floor
}

type wayGrid struct {
	m          Pather
	from, to   [3]float64
	u, v       [2]float64 // along the leg and across it, level
	length     float64
	iMin, iMax int
	jMax       int
	points     map[[2]int]*wayPoint
	looked     int
	step       float64 // metres between the grid's points (wayCell)
	budget     int     // points looked at, at most (wayPointMax)
}

// FindPath is the points a walk from `from` goes through to `to` (`to` last), round the walls; nil when the search
// finds no way within its corridor, or the leg is too short to need one: the walk then goes straight.
func FindPath(from, to [3]float64, m Pather) [][3]float64 {
	return findPath(from, to, m, wayCell, waySide, wayPointMax)
}

// wideSearches are the searches FindPathWide makes after FindPath's own, each in a wider corridor on a coarser grid: a
// half-metre grid still has a point in a doorway 1.5 m wide once Clearance is kept from both posts.
var wideSearches = []struct {
	cell, side float64
	budget     int
}{{0.5, 25, 250000}, {0.5, 60, 600000}, {1, 120, 600000}}

// FindPathWide is FindPath for a leg across a map (an AI player's way from its spawn to the other team's): when the
// corridor 6 m either side of the straight line holds no way, it looks again in wider ones.
func FindPathWide(from, to [3]float64, m Pather) [][3]float64 {
	if way := FindPath(from, to, m); way != nil {
		return way
	}
	for _, s := range wideSearches {
		if way := findPath(from, to, m, s.cell, s.side, s.budget); way != nil {
			return way
		}
	}
	return nil
}

// FindPathNear is FindPath and then the first of FindPathWide's wider corridors alone: for a leg of a mission's unit, which
// has the players' field for the rest (Retribution round 36: a leg with no way burnt all three corridors, 1.45 million
// points, and the units asked such legs again every few seconds).
func FindPathNear(from, to [3]float64, m Pather) [][3]float64 {
	if way := FindPath(from, to, m); way != nil {
		return way
	}
	s := wideSearches[0]
	return findPath(from, to, m, s.cell, s.side, s.budget)
}

// findPath is the search on a grid of cell metres, side metres either side of the leg and past its ends, looking at no
// more than budget points.
func findPath(from, to [3]float64, m Pather, cell, side float64, budget int) [][3]float64 {
	dx, dz := to[0]-from[0], to[2]-from[2]
	length := math.Hypot(dx, dz)
	if length < 2*cell || m == nil {
		return nil
	}
	g := &wayGrid{
		m: m, from: from, to: to, u: [2]float64{dx / length, dz / length}, v: [2]float64{-dz / length, dx / length},
		length: length, iMin: -int(side / cell), iMax: int(math.Ceil((length + side) / cell)),
		jMax: int(side / cell), points: map[[2]int]*wayPoint{}, step: cell, budget: budget,
	}
	end := [2]int{int(math.Round(length / cell)), 0}
	cells := g.search([2]int{0, 0}, end)
	if cells == nil {
		return nil
	}
	return g.round(g.pull(cells))
}

// place is the level place of grid point (i, j).
func (g *wayGrid) place(i, j int) (float64, float64) {
	a, b := float64(i)*g.step, float64(j)*g.step
	return g.from[0] + g.u[0]*a + g.v[0]*b, g.from[2] + g.u[1]*a + g.v[1]*b
}

// point is grid point (i, j) reached from a floor at height y: its own floor within a step of y, and its room.
func (g *wayGrid) point(i, j int, y float64) *wayPoint {
	key := [2]int{i, j}
	if p, ok := g.points[key]; ok {
		return p
	}
	g.looked++
	x, z := g.place(i, j)
	p := &wayPoint{x: x, z: z}
	ground, ok := g.m.Ground(x, z, y+wayStep, y-wayStep)
	if !ok {
		// a point on the edge between two of the floor's triangles misses both, and a route's points lie on the floor's
		// tiles' grid, so a whole row of the search's can: a centimetre off finds the floor
		ground, ok = g.m.Ground(x+wayNudge, z+wayNudge/2, y+wayStep, y-wayStep)
	}
	if ok {
		p.y, p.ok = ground, true
		p.room = wayRoom
		for k := range 16 {
			a := float64(k) * math.Pi / 8
			for _, h := range []float64{0.7, 1.4} {
				if d, hit := g.m.Wall(x, ground+h, z, math.Sin(a), math.Cos(a), wayRoom); hit && d < p.room {
					p.room = d
				}
			}
		}
	}
	g.points[key] = p
	return p
}

// open reports whether a walk may stand at the point: on a floor, its body off the walls, or by either end of the leg.
func (g *wayGrid) open(p *wayPoint) bool {
	if !p.ok {
		return false
	}
	return p.room >= Clearance || g.byEnd(p)
}

// byEnd reports whether the point is within wayFree of either end of the leg, whose own places may be by a wall.
func (g *wayGrid) byEnd(p *wayPoint) bool {
	return math.Hypot(p.x-g.from[0], p.z-g.from[2]) <= wayFree || math.Hypot(p.x-g.to[0], p.z-g.to[2]) <= wayFree
}

// search is an A* over the grid from start to end, eight ways from each point; the cells of the way, start first.
func (g *wayGrid) search(start, end [2]int) [][2]int {
	type node struct {
		cost float64
		from [2]int
		done bool
	}
	nodes := map[[2]int]*node{start: {}}
	first := g.point(start[0], start[1], g.from[1])
	if !first.ok {
		return nil
	}
	ex, ez := g.place(end[0], end[1])
	open := &wayHeap{}
	heap.Push(open, wayItem{cell: start, rank: math.Hypot(ex-first.x, ez-first.z)})
	for open.Len() > 0 && g.looked < g.budget {
		item := heap.Pop(open).(wayItem)
		at := nodes[item.cell]
		if at.done {
			continue
		}
		at.done = true
		if item.cell == end {
			var cells [][2]int
			for c := end; ; c = nodes[c].from {
				cells = append([][2]int{c}, cells...)
				if c == start {
					return cells
				}
			}
		}
		here := g.points[item.cell]
		for di := -1; di <= 1; di++ {
			for dj := -1; dj <= 1; dj++ {
				next := [2]int{item.cell[0] + di, item.cell[1] + dj}
				if (di == 0 && dj == 0) || next[0] < g.iMin || next[0] > g.iMax || next[1] < -g.jMax || next[1] > g.jMax {
					continue
				}
				if n, ok := nodes[next]; ok && n.done {
					continue
				}
				p := g.point(next[0], next[1], here.y)
				if !g.open(p) || math.Abs(p.y-here.y) > wayStep {
					continue
				}
				step := math.Hypot(p.x-here.x, p.z-here.z)
				cost := at.cost + step*(1+wayWeight*(wayRoom-math.Min(p.room, wayRoom))/wayRoom)
				if n, ok := nodes[next]; ok && n.cost <= cost {
					continue
				}
				nodes[next] = &node{cost: cost, from: item.cell}
				heap.Push(open, wayItem{cell: next, rank: cost + math.Hypot(ex-p.x, ez-p.z)})
			}
		}
	}
	return nil
}

// pull is the way's points with each run between two of them that keeps its room left straight: from each point, the
// farthest later one it reaches in a line with wayComfort all along, or as much as the searched way kept between them
// where it kept less. The last point is the leg's own end.
func (g *wayGrid) pull(cells [][2]int) [][3]float64 {
	var out [][3]float64
	at := 0
	for at < len(cells)-1 {
		next := at + 1
		for k := len(cells) - 1; k > at+1; k-- {
			need := wayComfort
			for _, c := range cells[at+1 : k] {
				if p := g.points[c]; !g.byEnd(p) {
					need = math.Min(need, p.room)
				}
			}
			if g.clear(cells[at], cells[k], need) {
				next = k
				break
			}
		}
		p := g.points[cells[next]]
		out = append(out, [3]float64{p.x, p.y, p.z})
		at = next
	}
	if len(out) > 0 {
		out[len(out)-1] = g.to
	}
	return out
}

// round is the pulled way with each corner (a point between two others, the leg's start first) taken round a curve: the
// circle's arc that meets the leg before it wayRound back from the corner and the leg after it as far on (at most half
// of either leg), its points wayArc of turn apart at most, where the grid along it keeps the corner's own room less
// wayCut, and never less than Clearance; else an arc half as wide; else the corner as it was. The leg's end stays.
func (g *wayGrid) round(way [][3]float64) [][3]float64 {
	if len(way) < 2 {
		return way
	}
	points := append([][3]float64{g.from}, way...)
	var out [][3]float64
	for k := 1; k < len(points)-1; k++ {
		out = append(out, g.corner(points[k-1], points[k], points[k+1])...)
	}
	return append(out, points[len(points)-1])
}

// corner is the points a way turns through at p, between a before it and b after it.
func (g *wayGrid) corner(a, p, b [3]float64) [][3]float64 {
	la, lb := math.Hypot(a[0]-p[0], a[2]-p[2]), math.Hypot(b[0]-p[0], b[2]-p[2])
	if la < g.step || lb < g.step {
		return [][3]float64{p}
	}
	in := [2]float64{(p[0] - a[0]) / la, (p[2] - a[2]) / la}
	out := [2]float64{(b[0] - p[0]) / lb, (b[2] - p[2]) / lb}
	turn := math.Acos(math.Max(-1, math.Min(1, in[0]*out[0]+in[1]*out[1])))
	at, ok := g.cell(p[0], p[2])
	if turn <= wayArc || turn >= math.Pi-wayArc || !ok {
		return [][3]float64{p}
	}
	side := 1.0 // the arc's centre is to the left of the way in, or to its right
	if in[0]*out[1]-in[1]*out[0] < 0 {
		side = -1
	}
	need := math.Max(Clearance, math.Min(wayComfort, g.point(at[0], at[1], p[1]).room)-wayCut)
	n := int(math.Ceil(turn / wayArc))
	for d := math.Min(wayRound, math.Min(la, lb)/2); d >= wayRound/4; d /= 2 {
		r := d / math.Tan(turn/2)
		x, z := p[0]-in[0]*d, p[2]-in[1]*d
		y0, y1 := p[1]+(a[1]-p[1])*d/la, p[1]+(b[1]-p[1])*d/lb
		cx, cz := x-side*in[1]*r, z+side*in[0]*r
		curve := make([][3]float64, n+1)
		for s := range curve {
			f := float64(s) / float64(n)
			sin, cos := math.Sincos(side * turn * f)
			curve[s] = [3]float64{cx + (x-cx)*cos - (z-cz)*sin, y0 + (y1-y0)*f, cz + (x-cx)*sin + (z-cz)*cos}
		}
		if g.keeps(curve, need) {
			return curve
		}
	}
	return [][3]float64{p}
}

// cell is the grid point nearest the level place (x, z), and whether the grid has it.
func (g *wayGrid) cell(x, z float64) ([2]int, bool) {
	dx, dz := x-g.from[0], z-g.from[2]
	i := int(math.Round((dx*g.u[0] + dz*g.u[1]) / g.step))
	j := int(math.Round((dx*g.v[0] + dz*g.v[1]) / g.step))
	return [2]int{i, j}, i >= g.iMin && i <= g.iMax && j >= -g.jMax && j <= g.jMax
}

// keeps reports whether the grid is open with need of room all along the line through the points.
func (g *wayGrid) keeps(points [][3]float64, need float64) bool {
	prev, ok := g.cell(points[0][0], points[0][2])
	if !ok {
		return false
	}
	if p := g.point(prev[0], prev[1], points[0][1]); !g.open(p) || (p.room < need && !g.byEnd(p)) {
		return false
	}
	for _, pt := range points[1:] {
		next, ok := g.cell(pt[0], pt[2])
		if !ok || !g.clear(prev, next, need) {
			return false
		}
		prev = next
	}
	return true
}

// clear reports whether the grid is open all along the line between two cells with need of room (but by the leg's
// ends), a step at a time, each within a step of the one before.
func (g *wayGrid) clear(a, b [2]int, need float64) bool {
	steps := int(math.Ceil(math.Hypot(float64(b[0]-a[0]), float64(b[1]-a[1])) * 2))
	y := g.points[a].y
	for s := 1; s <= steps; s++ {
		f := float64(s) / float64(steps)
		i := int(math.Round(float64(a[0]) + float64(b[0]-a[0])*f))
		j := int(math.Round(float64(a[1]) + float64(b[1]-a[1])*f))
		p := g.point(i, j, y)
		if !g.open(p) || math.Abs(p.y-y) > wayStep || (p.room < need && !g.byEnd(p)) {
			return false
		}
		y = p.y
	}
	return true
}

type wayItem struct {
	cell [2]int
	rank float64
}

type wayHeap []wayItem

func (h wayHeap) Len() int           { return len(h) }
func (h wayHeap) Less(i, j int) bool { return h[i].rank < h[j].rank }
func (h wayHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *wayHeap) Push(x any)        { *h = append(*h, x.(wayItem)) }
func (h *wayHeap) Pop() any {
	old := *h
	item := old[len(old)-1]
	*h = old[:len(old)-1]
	return item
}
