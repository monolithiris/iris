// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"math"
	"slices"
	"sync"
)

// A way over the walkable set, after commit 67a72b2d (nav/path.go).
//
// The way (Path) searches the walkable voxels (A*, the eight level neighbours) with the client's floor walk's step rule (: a
// neighbour column at the same height, else one voxel up, else one down), keeps a diagonal step off a corner (both its sides
// walkable), and pulls the found voxels straight wherever the floor walk between two of them stays on walkable voxels. A step's cost,
// the heuristic's weight and the rule for a node already open are the client's path search's (cost.go; the client's search runs over
// its own candidates, the server's over voxels). The voxels as candidates, the straightening and PathLimit are the server's own
// choice (HYPOTHESIS, gap-training-bots: refuted by a retail training bot that walks a way this search does not find).

// step is the walkable voxel of the neighbour column (dx, dz) a walker steps to from v: the same height, else one up, else
// one down.
func (g *Grid) step(v Voxel, dx, dz int) (Voxel, bool) {
	x, z := v.X+dx, v.Z+dz
	if w := (Voxel{x, v.Y, z}); g.Walkable(w) {
		return w, true
	}
	if w := (Voxel{x, v.Y + 1, z}); g.Walkable(w) {
		return w, true
	}
	if w := (Voxel{x, v.Y - 1, z}); g.Walkable(w) {
		return w, true
	}
	return Voxel{}, false
}

// edge reports whether a walkable voxel lies within reach voxels of the walkable set's edge along x or z.
func (g *Grid) edge(v Voxel, reach int) bool {
	for _, d := range [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		at := v
		for range reach {
			next, ok := g.step(at, d[0], d[1])
			if !ok {
				return true
			}
			at = next
		}
	}
	return false
}

// PathLimit is the most voxels a search looks at.
const PathLimit = 400000

// ClearLimit is the most voxels a training bot's search against the match's current geometry (TowardClearWithin) looks at; at the
// limit it ends as a way that does not reach its goal does, at the searched voxel nearest the goal. Such a search runs on the match's tick (one a
// tick: match.Match.spareWay) and asks the geometry about five wall rays a step. MEASURED (2026-11-27, live match 49DB): a Practice Range training bot's search toward
// a goal it could not reach looked at every voxel it reached, its tick took 687 ms; on the bench a search toward a goal across the
// map looked at 71102 voxels with 1.45 M wall rays in 1.65 s, and stops at this limit in 49 ms. The limit
// is the server's choice, twice the most a way that reached its goal needed: MEASURED (2026-11-28) over replays of nine Practice
// Range sessions, 7948 such searches, every one reached its goal within 1006 voxels. The Tutorial guide has a limit of its own
// (match.petSearchLimit).
const ClearLimit = 2048

type pathNode struct {
	v      Voxel
	g, f   float64
	parent *pathNode
	index  int
	closed bool
}

type openList []*pathNode

func (o openList) Len() int           { return len(o) }
func (o openList) Less(i, j int) bool { return o[i].f < o[j].f }
func (o openList) Swap(i, j int)      { o[i], o[j] = o[j], o[i]; o[i].index = i; o[j].index = j }
func (o *openList) Push(x any)        { n := x.(*pathNode); n.index = len(*o); *o = append(*o, n) }
func (o *openList) Pop() any {
	old := *o
	n := old[len(old)-1]
	*o = old[:len(old)-1]
	return n
}

// NearXZ and NearY are the voxels around a position Nearest looks through: 2 m to the side, about 4 m up and down (the server's
// choice, HYPOTHESIS: a bot stands at a wall's foot, off the walkable set the grid keeps a voxel or more from it, and a
// control point's goal is its zone box's centre, metres over the floor).
const (
	NearXZ = 8
	NearY  = 12
)

// Nearest is the walkable voxel a position stands in (Locate), else the walkable voxel nearest to it within NearXZ voxels to
// the side and NearY up or down (in metres); false when there is none.
func (g *Grid) Nearest(p [3]float32) (Voxel, bool) {
	return g.nearest(p, nil, false)
}

// nearest is Nearest of the voxels clear lets a walker at p get to (nil: every one): the least distance, the first in the scan of equal
// ones. pure says clear does nothing but answer (TowardClear's pure): it is then asked from the nearest out, until it lets one.
func (g *Grid) nearest(p [3]float32, clear Bridge, pure bool) (Voxel, bool) {
	if v, ok := g.Locate(p); ok && (clear == nil || clear(p, v.Point())) {
		return v, true
	}
	c := VoxelOf(p)
	best, found := float32(math.MaxFloat32), Voxel{}
	ok := false
	type near struct {
		d float32
		v Voxel
	}
	var byDistance []near
	for dx := -NearXZ; dx <= NearXZ; dx++ {
		for dz := -NearXZ; dz <= NearXZ; dz++ {
			for dy := -NearY; dy <= NearY; dy++ {
				v := Voxel{c.X + dx, c.Y + dy, c.Z + dz}
				if !g.Walkable(v) {
					continue
				}
				x, y, z := float32(dx)*VoxelXZ, float32(dy)*VoxelY, float32(dz)*VoxelXZ
				d := x*x + y*y + z*z
				if pure && clear != nil {
					byDistance = append(byDistance, near{d, v})
				} else if d < best && (clear == nil || clear(p, v.Point())) {
					best, found, ok = d, v, true
				}
			}
		}
	}
	slices.SortStableFunc(byDistance, func(a, b near) int { return cmp.Compare(a.d, b.d) })
	for _, n := range byDistance {
		if clear(p, n.v.Point()) {
			return n.v, true
		}
	}
	return found, ok
}

// FarXZ and FarY are how far nearestFar looks: 12 m to the side, about 8 m up and down (the server's choice, HYPOTHESIS: MEASURED
// over the Vs AI maps' first goals and spawns, Hollywood's, Numbani's and Volskaya's first points have their zone's middle more than
// NearXZ from any walkable voxel, and some of Nepal's spawn points stand as far off it).
const (
	FarXZ = 48
	FarY  = 24
)

// nearestFar is Nearest for a position with no walkable voxel within its reach: the nearest of the first ring of columns around it
// that holds one, out to FarXZ. It runs off the tick, and only for such a position; the answer is kept by the position's voxel.
func (g *Grid) nearestFar(p [3]float32) (Voxel, bool) {
	c := VoxelOf(p)
	if known, ok := g.far.Load(c); ok {
		v, found := known.(Voxel)
		return v, found
	}
	for r := NearXZ + 1; r <= FarXZ; r++ {
		best, found, ok := float32(math.MaxFloat32), Voxel{}, false
		look := func(dx, dz int) {
			for dy := -FarY; dy <= FarY; dy++ {
				v := Voxel{c.X + dx, c.Y + dy, c.Z + dz}
				if !g.Walkable(v) {
					continue
				}
				x, y, z := float32(dx)*VoxelXZ, float32(dy)*VoxelY, float32(dz)*VoxelXZ
				if d := x*x + y*y + z*z; d < best {
					best, found, ok = d, v, true
				}
			}
		}
		for i := -r; i <= r; i++ {
			look(i, -r)
			look(i, r)
			if i != -r && i != r {
				look(-r, i)
				look(r, i)
			}
		}
		if ok {
			g.far.Store(c, found)
			return found, true
		}
	}
	g.far.Store(c, false)
	return Voxel{}, false
}

// nearestAny is Nearest, else nearestFar.
func (g *Grid) nearestAny(p [3]float32) (Voxel, bool) {
	if v, ok := g.Nearest(p); ok {
		return v, true
	}
	return g.nearestFar(p)
}

// Path is the way over the walkable voxels from one position to another: the points the walk goes through, the end last
// (its own place, not its voxel's); false when either end stands on no walkable voxel (Locate) or no way joins them within
// PathLimit voxels. clearance is the metres a way keeps from the walkable set's edge where the passage allows it (a voxel
// within it costs twice its length).
func (g *Grid) Path(from, to [3]float32, clearance float32) ([][3]float32, bool) {
	start, ok := g.Locate(from)
	if !ok {
		return nil, false
	}
	goal, ok := g.Locate(to)
	if !ok {
		return nil, false
	}
	return g.search(start, goal, to, clearance, false)
}

// Toward is a bot's way (Path) between positions that may stand off the walkable set (Nearest: beside a wall, a control
// point's zone centre over its floor); when no way joins them, the way to the searched voxel nearest the end, ending at that
// voxel's point. The server's choice (HYPOTHESIS): a goal on a part of the set the walk does not join, such as a control
// point's raised floor seen from its stairs' foot, is walked to as near as the set allows.
func (g *Grid) Toward(from, to [3]float32, clearance float32) ([][3]float32, bool) {
	return g.TowardVia(from, to, clearance, nil)
}

// Bridge reports whether a walker gets from one voxel's point to another's across columns with no walkable voxel between them
// (the caller's collision: nothing stops it on the way); nil bridges nothing.
type Bridge func(from, to [3]float32) bool

// BridgeColumns and BridgeDrop bound a bridged step (search): at most BridgeColumns columns along one of the eight level ways,
// landing level or lower by at most BridgeDrop voxels (never higher than the step rule's one up). The server's choice
// (HYPOTHESIS, ai7): Ilios's spawn rooms (map 0x066D) are parts of the walkable set of their own; team 0's leaves by a ledge two
// columns wide and 8 voxels (2.8 m) high, team 1's by 13 columns (3.25 m) with no walkable voxel down to a floor 6 voxels lower,
// which the movers walk off or down. BridgeDrop is the stand-in for a walker whose data names no drop (StandInLeaps); a walker's
// own data sets its drop (Leaps.Down). BridgeColumns stays the stand-in for every walker: no data names how far a drop reaches.
const (
	BridgeColumns = 16
	BridgeDrop    = 12
)

// TowardVia is Toward whose search also steps across a gap in the walkable set where bridge allows it (search's bridged step).
func (g *Grid) TowardVia(from, to [3]float32, clearance float32, bridge Bridge) ([][3]float32, bool) {
	return g.TowardAround(from, to, clearance, bridge, nil)
}

// Box is a part of the world a way does not enter now, in metres: what stands in the walkable set only for a time, as a shut door.
type Box struct{ Low, High [3]float32 }

// boxes are Boxes in voxels. The walkable set is the map's alone, so it runs through a door whether the door is shut or not.
type boxes struct {
	low, high []Voxel
	// the boxes over each square of 1<<shift columns a side, from the corner (x, z) on, wide squares along x: a search asks for every voxel
	// it looks at, and a map has dozens of boxes
	x, z, wide int
	shift      uint
	over       [][]int32
}

// boxSquares is the most squares boxes are sorted into; boxes farther apart get larger squares.
const boxSquares = 4096

func newBoxes(list []Box) *boxes {
	if len(list) == 0 {
		return nil
	}
	b := &boxes{shift: 3}
	for _, x := range list {
		l, h := VoxelOf(x.Low), VoxelOf(x.High)
		if l.X > h.X || l.Y > h.Y || l.Z > h.Z {
			continue // inside out: it holds no voxel, and would give the squares a size below zero
		}
		b.low, b.high = append(b.low, l), append(b.high, h)
	}
	if len(b.low) == 0 {
		return nil
	}
	low, high := b.low[0], b.high[0]
	for i := range b.low {
		low.X, low.Z = min(low.X, b.low[i].X), min(low.Z, b.low[i].Z)
		high.X, high.Z = max(high.X, b.high[i].X), max(high.Z, b.high[i].Z)
	}
	b.x, b.z = low.X, low.Z
	deep := 0
	for ; ; b.shift++ {
		b.wide, deep = (high.X-low.X)>>b.shift+1, (high.Z-low.Z)>>b.shift+1
		if b.wide <= boxSquares && deep <= boxSquares && b.wide*deep <= boxSquares {
			break
		}
	}
	b.over = make([][]int32, b.wide*deep)
	for i, l := range b.low {
		h := b.high[i]
		for z := (l.Z - b.z) >> b.shift; z <= (h.Z-b.z)>>b.shift; z++ {
			for x := (l.X - b.x) >> b.shift; x <= (h.X-b.x)>>b.shift; x++ {
				b.over[z*b.wide+x] = append(b.over[z*b.wide+x], int32(i))
			}
		}
	}
	return b
}

// holds reports whether a box takes the voxel.
func (b *boxes) holds(v Voxel) bool {
	if b == nil {
		return false
	}
	x, z := (v.X-b.x)>>b.shift, (v.Z-b.z)>>b.shift
	if x < 0 || x >= b.wide || z < 0 || z*b.wide+x >= len(b.over) {
		return false
	}
	for _, i := range b.over[z*b.wide+x] {
		l, h := b.low[i], b.high[i]
		if v.X >= l.X && v.X <= h.X && v.Y >= l.Y && v.Y <= h.Y && v.Z >= l.Z && v.Z <= h.Z {
			return true
		}
	}
	return false
}

// Holds reports whether a walkable voxel lies in the box: a box that holds none takes nothing from the walkable set.
func (g *Grid) Holds(b Box) bool {
	low, high := VoxelOf(b.Low), VoxelOf(b.High)
	for x := low.X; x <= high.X; x++ {
		for z := low.Z; z <= high.Z; z++ {
			for y := low.Y; y <= high.Y; y++ {
				if g.Walkable(Voxel{x, y, z}) {
					return true
				}
			}
		}
	}
	return false
}

// Ends are the voxels that ways which fell short of their goal ended at. What is kept depends on who searched first, so each match
// keeps its own: with the grid's, which outlives a match, a Busan match with ten bots went another way from its 57th second on
// when one had played on the map before, and its recording did not replay.
type Ends struct {
	kept sync.Map // nearKey -> Voxel
}

// nearKey is what a way that fell short depends on: its goal, the boxes that stood in it then, and the walker's leaps.
type nearKey struct {
	goal  Voxel
	boxes uint64
	jumps bool
	leaps Leaps
}

// BoxesKey says whether two lists of boxes are the same, voxel for voxel.
func BoxesKey(list []Box) uint64 {
	h := fnv.New64a()
	for _, x := range list {
		for _, c := range [][3]float32{x.Low, x.High} {
			v := VoxelOf(c)
			fmt.Fprint(h, v.X, v.Y, v.Z, ";")
		}
	}
	return h.Sum64()
}

// TowardAround is TowardVia that goes round the boxes; when they shut the goal off, as a door the mode has not opened yet does, the way
// ends at the voxel it can reach nearest the goal.
func (g *Grid) TowardAround(from, to [3]float32, clearance float32, bridge Bridge, list []Box) ([][3]float32, bool) {
	return g.TowardFrom(from, to, clearance, bridge, list, nil)
}

// Reach reports whether a walker standing at a place can get to a walkable voxel's point (the caller's collision).
type Reach func(from, point [3]float32) bool

// nearestReached is the voxel nearest the place that reach allows, within Nearest's bounds; false for none.
func (g *Grid) nearestReached(p [3]float32, reach Reach) (Voxel, bool) {
	if v, ok := g.nearest(p, Bridge(reach), false); ok {
		return v, true
	}
	// nothing it can walk to near it: it stands on a deck the walkable set leaves out (Gibraltar's at (20, -110), MEASURED: 4 m over the floor
	// under it, a wall between), and the way starts at the deck's edge: the first ring out that holds a voxel it can get down to
	c := VoxelOf(p)
	best, found, ok := float32(math.MaxFloat32), Voxel{}, false
	for r := NearXZ + 1; r <= FarXZ; r++ {
		look := func(dx, dz int) {
			for dy := -FarY; dy <= NearY; dy++ {
				v := Voxel{c.X + dx, c.Y + dy, c.Z + dz}
				if !g.Walkable(v) {
					continue
				}
				x, y, z := float32(dx)*VoxelXZ, float32(dy)*VoxelY, float32(dz)*VoxelXZ
				if d := x*x + y*y + z*z; d < best && reach(p, v.Point()) {
					best, found, ok = d, v, true
				}
			}
		}
		for i := -r; i <= r; i++ {
			look(i, -r)
			look(i, r)
			if i != -r && i != r {
				look(-r, i)
				look(r, i)
			}
		}
		if ok {
			return found, true
		}
	}
	return found, false
}

// TowardFrom is TowardAround whose start is a voxel the walker can reach (reach; nil takes the nearest): a walker on what the walkable
// set leaves out, as a raised deck, has the floor under it nearest, and a way from there is one it cannot walk (MEASURED, Gibraltar).
// With no such voxel the nearest does.
func (g *Grid) TowardFrom(from, to [3]float32, clearance float32, bridge Bridge, list []Box, reach Reach) ([][3]float32, bool) {
	return g.TowardJumping(from, to, clearance, bridge, nil, list, reach)
}

// TowardJumping is TowardFrom whose search also jumps up a ledge where jump allows it (jumpUp).
func (g *Grid) TowardJumping(from, to [3]float32, clearance float32, bridge, jump Bridge, list []Box, reach Reach) ([][3]float32, bool) {
	return g.TowardRuled(from, to, clearance, bridge, jump, list, reach, standIn)
}

// TowardRuled is TowardJumping under the rules a walker's own data gives (Rules): its leaps bound the drops and jumps, its constraints
// cost or keep out what they name. A walker that stands where a constraint keeps the way out has no way.
func (g *Grid) TowardRuled(from, to [3]float32, clearance float32, bridge, jump Bridge, list []Box, reach Reach, rules Rules) ([][3]float32, bool) {
	start, ok := Voxel{}, false
	if reach != nil {
		start, ok = g.nearestReached(from, reach)
	}
	if !ok {
		start, ok = g.nearestAny(from)
	}
	if !ok {
		return nil, false
	}
	goal, ok := g.nearestAny(to)
	if !ok {
		return nil, false
	}
	if rules.rejects(start) {
		return nil, false
	}
	// a goal a way fell short of before: the way to where it ended, found at once while the start's part of the set joins it; a way
	// under constraints is not kept, as they move with what they name; nor is one followed that ends farther from the goal than it starts: it
	// was found from elsewhere (a spawn room, whose walkers cannot get out), and led every later walker back there
	key := nearKey{goal, BoxesKey(list), jump != nil, rules.Leaps}
	keeps := len(rules.Constraints) == 0
	ends := rules.Ends
	if ends == nil {
		ends = &g.near
	}
	shut := newBoxes(list)
	if sub, ok := ends.kept.Load(key); ok && keeps && length32(sub.(Voxel).Point(), goal.Point()) <= length32(start.Point(), goal.Point()) {
		if way, ok := g.searchWithClearance(start, sub.(Voxel), sub.(Voxel).Point(), clearance, false, bridge, jump, shut, nil, rules, false, PathLimit); ok {
			return way, true
		}
	}
	way, ok := g.searchWithClearance(start, goal, to, clearance, true, bridge, jump, shut, nil, rules, false, PathLimit)
	if ok && keeps && way[len(way)-1] != to {
		if end, found := g.Locate(way[len(way)-1]); found {
			ends.kept.Store(key, end)
		}
	}
	return way, ok
}

// TowardClear also validates ordinary steps and smoothing against the caller's
// current geometry. Such results are not stored in the immutable grid's partial
// path cache: a door opening, or another match's world, can change reachability. pure says clear does nothing but answer (it
// changes no state and makes no evaluation): the search then does not ask it of a step to a voxel already closed, whose
// answer the search drops.
func (g *Grid) TowardClear(from, to [3]float32, clearance float32, bridge, clear Bridge, pure bool) ([][3]float32, bool) {
	return g.TowardClearWithin(from, to, clearance, bridge, clear, pure, PathLimit)
}

// TowardClearWithin is TowardClear looking at limit voxels at most (0: PathLimit).
func (g *Grid) TowardClearWithin(from, to [3]float32, clearance float32, bridge, clear Bridge, pure bool, limit int) ([][3]float32, bool) {
	if clear == nil {
		return g.TowardVia(from, to, clearance, bridge)
	}
	start, ok := g.nearest(from, clear, pure)
	if !ok {
		return nil, false
	}
	goal, ok := g.Nearest(to)
	if !ok {
		return nil, false
	}
	way, ok := g.searchWithClearance(start, goal, to, clearance, true, bridge, nil, nil, clear, standIn, pure, limit)
	if ok && !clear(from, way[0]) {
		// Smoothing starts at the voxel centre. Keep that approach when the
		// first segment cannot be taken directly from the actor's position.
		way = append([][3]float32{start.Point()}, way...)
	}
	return way, ok
}

// ClearSearch is TowardClearWithin's search run a budget of voxels at a time (Run), for a caller on a tick that must not hold it for
// a whole search: one toward a goal it cannot reach looks at its whole limit. Its parts look at the voxels the whole search looks
// at, in the same order, so it ends with the same way when the geometry answers the same.
type ClearSearch struct {
	from  [3]float32
	start Voxel
	run   searchRun
	open  bool // false: it found no start or goal voxel, or has ended
}

// StartClearSearch begins TowardClearWithin's search from from to to (clear as there, for its start voxel). Run continues it; one
// left unfinished is given back with Drop.
func (g *Grid) StartClearSearch(from, to [3]float32, clearance float32, clear Bridge, pure bool, limit int) *ClearSearch {
	c := &ClearSearch{from: from}
	start, ok := g.nearest(from, clear, pure)
	if !ok {
		return c
	}
	goal, ok := g.Nearest(to)
	if !ok {
		return c
	}
	c.start, c.run, c.open = start, g.newSearch(start, goal, to, clearance, true, nil, standIn, pure, limit), true
	return c
}

// Run looks at up to budget more voxels, asking this call's geometry (bridge, clear and pure as TowardClearWithin's); done once
// the search has ended, with TowardClearWithin's way and ok. It is not run again after it is done.
func (c *ClearSearch) Run(budget int, bridge, clear Bridge, pure bool) (way [][3]float32, ok, done bool) {
	if !c.open {
		return nil, false, true
	}
	c.run.pure = pure
	if !c.run.run(len(c.run.s.nodes)+budget, bridge, nil, clear) {
		return nil, false, false
	}
	way, ok = c.run.finish(clear)
	c.Drop()
	if ok && !clear(c.from, way[0]) {
		way = append([][3]float32{c.start.Point()}, way...)
	}
	return way, ok, true
}

// Drop gives the search's space back; a search Run ended has given it back already.
func (c *ClearSearch) Drop() {
	if c.open {
		c.run.s.give()
		c.open = false
	}
}

// search is the A* of Path and Toward from voxel start to voxel goal (to: the end's own place); partial ends a way that does
// not reach the goal at the searched voxel nearest it.
func (g *Grid) search(start, goal Voxel, to [3]float32, clearance float32, partial bool) ([][3]float32, bool) {
	return g.searchVia(start, goal, to, clearance, partial, nil)
}

// bridged is the walkable voxel a walker reaches from v across a gap along (dx, dz) (Bridge, BridgeColumns, drop voxels down): the
// first column past v's neighbour holding one, its highest within the bounds, and the columns it crossed; false for none. A drop the
// bridge refuses may lie under the floor v is on, whose edge is farther out: the next column is asked then.
func (g *Grid) bridged(v Voxel, dx, dz, drop int, bridge Bridge) (Voxel, int, bool) {
	for after := 1; ; {
		w, cols, ok := g.landing(v, dx, dz, drop, after)
		if !ok {
			return Voxel{}, 0, false
		}
		if bridge(v.Point(), w.Point()) {
			return w, cols, true
		}
		if w.Y >= v.Y-1 {
			return Voxel{}, 0, false
		}
		after = cols
	}
}

// A jump up a ledge in a way (jumpUp). A voxel keeps back from a wall's foot and a ledge's edge, so a ledge's top is some columns from its foot.
// The rise is what no step takes and a jump does (MEASURED on the mover, DefaultData's body: 0.8 m is walked up, 0.85 m stops it, and a jump clears 1.5 m
// and not 2 m); 4 voxels are 1.4 m. A jump pays what the client's search adds to a transition of type 3 (cost.go).
// JumpRiseTop is the stand-in for a walker whose data names no jump (StandInLeaps); a walker's own data sets its rise (Leaps.Up), and one whose
// data names none still takes JumpRiseLow (0.7 m, under the mover's 0.8 m walked up). JumpColumns stays the stand-in for every walker.
const (
	JumpColumns = 4
	JumpRiseLow = 2
	JumpRiseTop = 4
)

// jumpUp is the walkable voxel a walker at v jumps up to along x or z within rise voxels, the nearest column first, the lowest rise first, and
// the columns it crossed.
func (g *Grid) jumpUp(v Voxel, dx, dz, rise int, jump Bridge) (Voxel, int, bool) {
	if dx != 0 && dz != 0 {
		return Voxel{}, 0, false
	}
	for i := 1; i <= JumpColumns; i++ {
		for dy := JumpRiseLow; dy <= rise; dy++ {
			w := Voxel{v.X + dx*i, v.Y + dy, v.Z + dz*i}
			if g.Walkable(w) && jump(v.Point(), w.Point()) {
				return w, i, true
			}
		}
	}
	return Voxel{}, 0, false
}

func (g *Grid) searchVia(start, goal Voxel, to [3]float32, clearance float32, partial bool, bridge Bridge) ([][3]float32, bool) {
	return g.searchAround(start, goal, to, clearance, partial, bridge, nil, nil)
}

func (g *Grid) searchAround(start, goal Voxel, to [3]float32, clearance float32, partial bool, bridge, jump Bridge, shut *boxes) ([][3]float32, bool) {
	return g.searchWithClearance(start, goal, to, clearance, partial, bridge, jump, shut, nil, standIn, false, PathLimit)
}

func (g *Grid) searchWithClearance(start, goal Voxel, to [3]float32, clearance float32, partial bool, bridge, jump Bridge, shut *boxes, clear Bridge, rules Rules, pure bool, limit int) ([][3]float32, bool) {
	r := g.newSearch(start, goal, to, clearance, partial, shut, rules, pure, limit)
	defer r.s.give()
	r.run(r.limit, bridge, jump, clear)
	return r.finish(clear)
}

// searchRun is searchWithClearance's A*: newSearch opens it, run looks at its voxels (all at once, or a budget at a time with the
// geometry of each call), finish draws its way. Parts run one after another look at the voxels one whole run looks at, in the
// same order, with the same random draws.
type searchRun struct {
	g          *Grid
	goal       Voxel
	to, aim    [3]float32
	partial    bool
	shut       *boxes
	rules      Rules
	pure       bool
	limit      int
	drop, rise int
	edges      *edgeSet
	random     pathRandom
	s          *searchSpace // taken from the pool by newSearch; the caller gives it back
	first      int32
	found      int32 // the goal's node once the search reached it; -1 before
	nearest    int32 // the searched voxel nearest the goal (least h), which the way ends at when no way reaches the goal
	sealed     bool  // the goal lies in a box (shut) the start is out of: no way reaches it, and nearestLooked ends the search
}

// sealedLooks is how many voxels a search with a sealed goal looks at before it first asks nearestLooked; each later ask comes after
// a quarter more.
const sealedLooks = 256

// sealedReach is the farthest from the goal (m) the nearest searched voxel may be for nearestLooked to look round the goal.
const sealedReach = 6

// nearestLooked is whether a search with a sealed goal has looked at every voxel a way could enter that is nearer the goal than the
// nearest it has, or in the goal's column, where a search ends: what it has left then changes nothing. A payload is such a goal:
// its box takes the voxels a walker to it heads for, and each search looked at the whole map.
func (r *searchRun) nearestLooked(nearest int32) bool {
	// f-g is the weighed distance from the middle of the step that reached a voxel, which for a walk's step lies at most half a step
	// (0.25 m) nearer than the voxel; the rest is a float's rounding. A leap's middle may lie nearer: only the voxels count for those.
	const half = 0.26
	n := &r.s.nodes[nearest]
	reach := float32(n.f-n.g)/heuristicWeight + half
	if reach > sealedReach {
		return false
	}
	side, up := int(reach/VoxelXZ)+1, int(reach/VoxelY)+1
	for dx := -side; dx <= side; dx++ {
		for dz := -side; dz <= side; dz++ {
			for dy := -up; dy <= up; dy++ {
				v := Voxel{r.goal.X + dx, r.goal.Y + dy, r.goal.Z + dz}
				column := dx == 0 && dz == 0 && abs(dy) <= 1
				if !column && length32(v.Point(), r.aim) > reach || !r.g.Walkable(v) || r.shut.holds(v) {
					continue
				}
				if at := r.s.slot(voxelKey(v)); r.s.keys[at] == 0 || !r.s.nodes[r.s.slots[at]].closed {
					return false
				}
			}
		}
	}
	return true
}

func (g *Grid) newSearch(start, goal Voxel, to [3]float32, clearance float32, partial bool, shut *boxes, rules Rules, pure bool, limit int) searchRun {
	r := searchRun{g: g, goal: goal, to: to, aim: goal.Point(), partial: partial, shut: shut, rules: rules, pure: pure, limit: limit, found: -1}
	r.drop, r.rise = rules.Leaps.drop(), rules.Leaps.rise()
	if reach := int(math.Ceil(float64(clearance / VoxelXZ))); reach > 0 {
		r.edges = g.edgesOf(reach)
	}
	r.random = newPathRandom(start, goal)
	s := takeSearchSpace()
	r.s = s
	r.first = s.node(start)
	s.nodes[r.first].g, s.nodes[r.first].f = 0, float64(weighed(0, length32(start.Point(), r.aim)))
	s.open = append(s.open, openEntry{s.nodes[r.first].f, r.first})
	s.nodes[r.first].index = 0
	r.nearest = r.first
	r.sealed = partial && shut.holds(goal) && !shut.holds(start)
	if r.limit <= 0 {
		r.limit = PathLimit
	}
	return r
}

// run looks at voxels until the search holds most of them (at most its limit); true once it has ended: it reached the goal, has
// nothing left open, or holds its limit.
func (r *searchRun) run(most int, bridge, jump Bridge, clear Bridge) bool {
	g, s, goal := r.g, r.s, r.goal
	drop, rise, edges, shut, rules, pure := r.drop, r.rise, r.edges, r.shut, r.rules, r.pure
	aim := r.aim
	h := func(p [3]float32) float32 { return length32(p, aim) } // the goal's heuristic (cost.go)
	random, nearest := r.random, r.nearest
	defer func() { r.random, r.nearest = random, nearest }()
	most = min(most, r.limit)
	looked, ask := 0, sealedLooks
	for len(s.open) > 0 && len(s.nodes) < most {
		if looked++; r.sealed && looked == ask {
			if r.nearestLooked(nearest) {
				return true
			}
			ask += ask / 4
		}
		at := s.pop()
		s.nodes[at].closed = true
		n := s.nodes[at] // a copy: the nodes move as they grow
		if n.f-n.g < s.nodes[nearest].f-s.nodes[nearest].g {
			nearest = at
		}
		if n.v.X == goal.X && n.v.Z == goal.Z && abs(n.v.Y-goal.Y) <= 1 {
			r.found = at
			return true
		}
		p := n.v.Point()
		e := p // the start's own place (the search's +0x200), else the middle of the step that reached the node
		if n.parent >= 0 {
			e = middle(s.nodes[n.parent].v.Point(), p)
		}
		inside := shut.holds(n.v)
		var straight [3][3]struct { // the steps along x or z, which the corners need too
			to Voxel
			ok bool
		}
		for _, d := range [4][2]int{{-1, 0}, {0, -1}, {0, 1}, {1, 0}} {
			at := &straight[d[0]+1][d[1]+1]
			at.to, at.ok = g.step(n.v, d[0], d[1])
		}
		for dx := -1; dx <= 1; dx++ {
			for dz := -1; dz <= 1; dz++ {
				if dx == 0 && dz == 0 {
					continue
				}
				corner := dx != 0 && dz != 0
				next, ok := straight[dx+1][dz+1].to, straight[dx+1][dz+1].ok
				if corner {
					next, ok = g.step(n.v, dx, dz)
				}
				kind := stepWalk
				if !ok { // a gap in the set the walker crosses (a ledge's drop, a ramp the set leaves out), else a ledge it jumps up
					w, found := Voxel{}, false
					if bridge != nil {
						w, _, found = g.bridged(n.v, dx, dz, drop, bridge)
						kind = stepGap
					}
					if !found && jump != nil {
						w, _, found = g.jumpUp(n.v, dx, dz, rise, jump)
						kind = stepJump
					}
					if !found {
						continue
					}
					next = w
				} else if corner && (!straight[dx+1][1].ok || !straight[1][dz+1].ok) { // off a corner: both its sides walkable
					continue
				}
				to := int32(-1) // the node of a voxel the search came to before
				if at := s.slot(voxelKey(next)); s.keys[at] != 0 {
					to = s.slots[at]
					if s.nodes[to].closed && (clear == nil || pure) {
						continue // a pure clear does nothing but answer, so it is not asked of a step to a closed voxel
					}
				}
				if !inside && shut.holds(next) || rules.rejects(next) {
					continue
				}
				c := relaxation{e: e, p: p, c: next.Point(), at: next, edge: edges != nil && edges.holds(g, next), rules: &rules, kind: kind, inside: inside}
				if clear != nil && pure {
					// nor of one passed over below whatever it answers: a walk's step (which draws no random number) that does not lower an
					// open voxel's f
					if to >= 0 && kind == stepWalk && s.nodes[to].index >= 0 {
						if cost, mid := c.cost(&random); float64(weighed(cost+float32(n.g), h(mid))) > s.nodes[to].f {
							continue
						}
					}
				}
				if clear != nil && !clear(p, next.Point()) {
					continue
				}
				if to < 0 {
					to = s.node(next)
				}
				m := &s.nodes[to]
				if m.closed {
					continue
				}
				cost, mid := c.cost(&random)
				gNext := cost + float32(n.g)
				fNext := weighed(gNext, h(mid))
				if m.index >= 0 && float64(fNext) > m.f {
					continue
				}
				m.g, m.f, m.parent = float64(gNext), float64(fNext), at
				if m.index >= 0 {
					s.fix(m.index)
				} else {
					s.push(to)
				}
			}
		}
	}
	return len(s.open) == 0 || len(s.nodes) >= r.limit
}

// finish is the way of a search that has ended (run): to the goal, else (partial) to the searched voxel nearest it.
func (r *searchRun) finish(clear Bridge) ([][3]float32, bool) {
	g, s, shut, rules := r.g, r.s, r.shut, r.rules
	found, end := r.found, r.to
	if found < 0 {
		if !r.partial || r.nearest == r.first {
			return nil, false
		}
		found, end = r.nearest, s.nodes[r.nearest].v.Point()
	}
	if clear != nil && !clear(s.nodes[found].v.Point(), end) {
		end = s.nodes[found].v.Point()
	}
	var cells []Voxel
	for n := found; n >= 0; n = s.nodes[n].parent {
		cells = append(cells, s.nodes[n].v)
	}
	for i, j := 0, len(cells)-1; i < j; i, j = i+1, j-1 {
		cells[i], cells[j] = cells[j], cells[i]
	}
	// pulled straight: from each kept voxel the farthest later one the floor walk reaches in a line
	var way [][3]float32
	at := 0
	for at < len(cells)-1 {
		next := at + 1
		for k := len(cells) - 1; k > at+1; k-- {
			if g.straight(cells[at], cells[k], shut) && rules.keepsOut(cells[at].Point(), cells[k].Point()) &&
				(clear == nil || clear(cells[at].Point(), cells[k].Point())) {
				next = k
				break
			}
		}
		if next < len(cells)-1 {
			way = append(way, cells[next].Point())
		}
		at = next
	}
	return append(way, end), true
}

// straight reports whether the floor walk goes from one voxel to the other in a line: every column the line crosses (the
// 2D walk of the client's floor walk, one column along x, z or both at a time) has a walkable voxel a step from the last,
// and the columns beside the line too (a way does not graze a corner).
func (g *Grid) straight(a, b Voxel, shut *boxes) bool {
	dx, dz := b.X-a.X, b.Z-a.Z
	n := max(abs(dx), abs(dz))
	if n == 0 {
		return true
	}
	at := a
	inside := shut.holds(a) // a line from inside a box may run on in it to where it leaves, and never enters one (cost.go)
	for i := 1; i <= n; i++ {
		x := a.X + int(math.Round(float64(dx*i)/float64(n)))
		z := a.Z + int(math.Round(float64(dz*i)/float64(n)))
		next, ok := g.step(at, x-at.X, z-at.Z)
		if !ok || abs(x-at.X) > 1 || abs(z-at.Z) > 1 {
			return false
		}
		if held := shut.holds(next); held && !inside {
			return false
		} else if !held {
			inside = false
		}
		if x != at.X && z != at.Z { // a diagonal step: both its sides
			if _, s := g.step(at, x-at.X, 0); !s {
				return false
			}
			if _, s := g.step(at, 0, z-at.Z); !s {
				return false
			}
		}
		at = next
	}
	return abs(at.Y-b.Y) <= 1
}
