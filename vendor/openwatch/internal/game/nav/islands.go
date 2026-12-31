// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nav

import (
	"math"
	"math/bits"
	"slices"
)

// The walkable set's islands: its parts that a walker can go between by the floor walk's step (step: a neighbour column at
// the same height, one voxel up or one down), and their sizes in nodes.
//
// The AI's navigation facts ask for them (STUConfigVarAITestNoPathStuckOnSmallIsland {m_pathFrom, m_pathTo,
// m_maxIslandNodeSize}, STUConfigVarAIFindDirectionToMainPathIsland {m_controllerEntity, m_distanceIncrement, m_maxDistance};
// the AI's unstick behaviour 0x0C83 n17, n6). The client has no code for either class (no PC, no runtime record on the
// console: the static analysis absence rows of the unit AI specification, B2), so their reading is the server's, INFERRED from the names
// and fields:
// - an island is a connected part of the walkable set under the walk's step, both ways (a step up from a voxel is a step down
// back to it), with no bridge, drop or jump (the drop and climb limits of MovementAspect_JumpDown and _JumpUp are the way
// search's, not read here);
// - a node is a leaf of the walkable set: the smallest record of the data with a place of its own (a leaf's point, table 8,
// and its ledge faces), about 1 x 1.4 x 1 m.
//
// Whether a voxel is on the main island is the data's, not this flood's: the map names its main islands (m_mainIslandIDs of the
// tactical volume map) and a voxel is on one when its tactical volume's island is one of them (Grid.OnMainIsland, the test
// STUConfigVarGetClosestMainIslandSurface makes, PC). A voxel in no tactical volume, or of a map with none, is on no
// main island.
//
// The islands are found once per grid, over every walkable voxel, when first asked. Under boxes that take voxels out of the set
// (IslandsAround) only the grid's islands the boxes touch can change, and of those only round the boxes: the parts such an island
// falls into are found by searches from the voxels next to the boxes (cutTaken), once per list of boxes. A recount of the whole
// set took about 100 ms of a tick on the mission maps each time a door's box moved.
//
// What the boxes take is the server's navigation re-cut (match's path cuts): the developers say the path data system rebuilds the
// walkable surfaces where a door opens or a breakable breaks, on the server as on the client (the architecture talk, 00:48:15), and
// the client re-bakes its own grid round the entities its path data invalidation components list (files them,
// re-bakes). The islands answer the AI's facts on the set as it is cut now, so a floor a shut door closes off is an island of its
// own until the door opens.

// islandSet is every walkable voxel's island.
type islandSet struct {
	base []int32 // a block's first voxel number, by cell index * 64 + the top mask's bit; -1 for a block with no walkable voxel
	// before are, for each block with a walkable voxel (block: its place in before, by the same index), the walkable voxels of
	// its bricks before each brick: a voxel's number reads them once instead of counting up to 63 bricks each time
	block  []int32
	before []uint16
	island []int32 // each voxel's island (its root voxel's number)
	nodes  map[int32]int
	heads  []uint8 // each voxel's count of the leaves it is the first voxel of: the nodes it counts for its island
	// back are each voxel's walkable voxels that step to it from beside it (cutNeighbours), a bit for each of stepNeighbours's
	// twelve looks back: bit d*3+k for the voxel one step against direction d and dy[k] up (backLooks); found with the islands
	back []uint16
	// next are each voxel's neighbours on the walk (cutNeighbours) by number, each once and in the walk's order, from next[at[n]]
	// to next[at[n+1]]: a cut's searches step on these alone (found with the islands, 12-41 MB a map in 1.74)
	at   []int32
	next []int32
}

// stepDirections are the four directions of a step, in the order stepNeighbours takes them.
var stepDirections = [4][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}

// backLooks are the heights stepNeighbours looks back at, in its order.
var backLooks = [3]int{0, 1, -1}

// cutSet is the islands under a list of boxes, as they differ from the grid's own (islandSet) or from another cut's (parent: a cut
// made from the nearest kept one, deriveCut). A voxel's label is the newest moved entry of the chain for it, else its island,
// joined into the labels later cuts of the chain joined it into; a label's nodes are the newest of the chain's, else its
// island's. Two voxels are on one island under the boxes when their labels are one: the labels themselves name nothing.
type cutSet struct {
	parent  *cutSet
	depth   int             // the cuts above it in its chain
	moved   map[int32]int32 // the voxels this cut gave a label
	joined  map[int32]int32 // the labels this cut joined into another
	nodes   map[int32]int   // the nodes of the labels this cut counted again
	taken   []int32         // the voxels the boxes take
	flooded int
}

// maxCutDepth is the longest chain of cuts made from cuts: a cut that would make a longer one is made whole.
const maxCutDepth = 8

// label is a walkable voxel's label under the cut.
func (c *cutSet) label(s *islandSet, n int32) int32 {
	var chain [maxCutDepth + 1]*cutSet
	k, l, from := 0, s.island[n], -1
	for x := c; x != nil; x = x.parent {
		chain[k] = x
		if m, ok := x.moved[n]; ok {
			l, from = m, k
			break
		}
		k++
	}
	if from < 0 {
		from = k
	}
	for j := from - 1; j >= 0; j-- {
		if to, ok := chain[j].joined[l]; ok {
			l = to
		}
	}
	return l
}

// nodesOf is a label's nodes under the cut.
func (c *cutSet) nodesOf(s *islandSet, l int32) int {
	for x := c; x != nil; x = x.parent {
		if n, ok := x.nodes[l]; ok {
			return n
		}
	}
	return s.nodes[l]
}

// Island is the island a walkable voxel is on: Nodes its size in nodes, Main whether the voxel is on an authored main island.
type Island struct {
	ID    int32
	Nodes int
	Main  bool
}

// Islands are the walkable set's islands with the voxels some boxes take left out of it (IslandsAround).
type Islands struct {
	g    *Grid
	s    *islandSet
	cut  *cutSet
	shut *boxes
}

// IslandsAround are the islands of the walkable set less the voxels the boxes take: a voxel a box takes is on no island, and two
// parts it alone joined are two islands. With no box they are the grid's own (IslandOf). The islands
// of the last keptCuts lists are kept (keptCut).
func (g *Grid) IslandsAround(list []Box) *Islands {
	if len(list) == 0 {
		return &Islands{g: g, s: g.islandSet()}
	}
	shut := newBoxes(list)
	key := BoxesKey(list)
	s := g.islandSet()
	g.cutMu.Lock()
	defer g.cutMu.Unlock()
	return &Islands{g: g, s: s, cut: g.keptCut(s, shut, key), shut: shut}
}

// CutKept is whether the islands under the list are kept by its own key, so a question about them cuts nothing (match's precut
// makes them so before a bot asks).
func (g *Grid) CutKept(list []Box) bool {
	key := BoxesKey(list)
	g.cutMu.Lock()
	defer g.cutMu.Unlock()
	for _, k := range g.cuts {
		if k.key == key {
			return true
		}
	}
	return false
}

// keptCut is a list of boxes kept in Grid.cuts with the islands under it, by the list's key and by the key of the walkable voxels
// it takes (takenKey). Many lists take the same voxels: each step of a door's clip is a list of its own (Ilios: a door's box
// moves a voxel every tick or two while it opens), but a door rising from the floor takes the floor's voxels until it clears
// them and a slab that bobs above the floor takes none.
type keptCut struct {
	key, taken uint64
	cut        *cutSet
}

// keptCuts is how many cuts a grid keeps (a list that takes the voxels of one kept is kept too, with the same cut).
const keptCuts = 8

// keptCut is the cut of the list whose key it is: the one kept for that key, else the one kept for the same taken voxels, else made
// now; kept in the place of the one asked least lately. The caller holds cutMu.
func (g *Grid) keptCut(s *islandSet, shut *boxes, key uint64) *cutSet {
	for i, k := range g.cuts {
		if k.key == key {
			g.keepNewest(i)
			return k.cut
		}
	}
	_, taken := g.takenVoxels(s, shut)
	tk := takenKey(taken)
	for i, k := range g.cuts {
		if k.taken == tk {
			g.keepNewest(i)
			g.keepCut(keptCut{key: key, taken: tk, cut: k.cut})
			return k.cut
		}
	}
	var c *cutSet
	if parent, added, freed := g.nearestCut(s, taken); parent != nil {
		c = g.deriveCut(s, parent, taken, added, freed)
	} else {
		c = g.cutTaken(s, taken)
	}
	g.keepCut(keptCut{key: key, taken: tk, cut: c})
	return c
}

// nearestCut is the kept cut whose taken voxels differ least from these, and the voxels these take that it does not (added) and
// it takes that these do not (freed); nil when none differs by fewer than these take, or its chain is as long as maxCutDepth.
// The caller holds cutMu.
func (g *Grid) nearestCut(s *islandSet, taken []int32) (*cutSet, []int32, []int32) {
	marks := g.cutMarksFor(s)
	for _, n := range taken {
		marks[n] = markTaken
	}
	defer func() {
		for _, n := range taken {
			marks[n] = 0
		}
	}()
	var best *cutSet
	most := len(taken)
	for _, k := range g.cuts {
		c := k.cut
		if c.depth >= maxCutDepth || c == best {
			continue
		}
		freed := 0
		for _, n := range c.taken {
			if marks[n] != markTaken {
				freed++
			}
		}
		if d := freed + len(taken) - (len(c.taken) - freed); d < most {
			best, most = c, d
		}
	}
	if best == nil {
		return nil, nil, nil
	}
	var added, freed []int32
	for _, n := range best.taken {
		if marks[n] == markTaken {
			marks[n] = markBoth
		} else {
			freed = append(freed, n)
		}
	}
	for _, n := range taken {
		if marks[n] == markTaken {
			added = append(added, n)
		}
		marks[n] = markTaken
	}
	return best, added, freed
}

// deriveCut is the cut of the taken voxels made from a kept cut (parent) whose taken voxels differ from them by the added and the
// freed: a freed voxel joins the labels round it into one (no search), then the searches of cutTaken run from round the added
// voxels alone, in the labels they touch. Its labels are not cutTaken's, its islands are (TestCutsMadeFromCutsAreTheRecounts).
// The caller holds cutMu.
func (g *Grid) deriveCut(s *islandSet, parent *cutSet, taken, added, freed []int32) *cutSet {
	c := &cutSet{parent: parent, depth: parent.depth + 1, moved: map[int32]int32{}, joined: map[int32]int32{}, nodes: map[int32]int{},
		taken: slices.Clone(taken)}
	marks := g.cutMarksFor(s)
	var touched []int32
	defer func() {
		for _, n := range touched {
			marks[n] = 0
		}
	}()
	mark := func(n, m int32) {
		marks[n] = m
		touched = append(touched, n)
	}
	for _, n := range taken {
		mark(n, markTaken)
	}
	// the freed voxels: each joins the labels of the voxels round it that are not taken, and the freed voxels round it
	for _, n := range freed {
		mark(n, markFreed)
	}
	up := map[int64]int64{}
	var find func(x int64) int64
	find = func(x int64) int64 {
		p, ok := up[x]
		if !ok || p == x {
			return x
		}
		r := find(p)
		up[x] = r
		return r
	}
	join := func(a, b int64) {
		if a, b = find(a), find(b); a != b {
			up[max(a, b)] = min(a, b)
		}
	}
	const freedKey = int64(1) << 40 // a freed voxel's key, apart from every label's
	for _, n := range freed {
		up[freedKey+int64(n)] = freedKey + int64(n)
		for _, m := range s.next[s.at[n]:s.at[n+1]] {
			switch marks[m] {
			case markTaken:
			case markFreed:
				join(freedKey+int64(n), freedKey+int64(m))
			default:
				l := int64(parent.label(s, m))
				if _, ok := up[l]; !ok {
					up[l] = l
				}
				join(freedKey+int64(n), l)
			}
		}
	}
	type group struct {
		labels []int32
		voxels []int32
	}
	groups := map[int64]*group{}
	for x := range up {
		r := find(x)
		gr := groups[r]
		if gr == nil {
			gr = &group{}
			groups[r] = gr
		}
		if x >= freedKey {
			gr.voxels = append(gr.voxels, int32(x-freedKey))
		} else {
			gr.labels = append(gr.labels, int32(x))
		}
	}
	for _, gr := range groups {
		to := int32(0)
		if len(gr.labels) > 0 {
			to = slices.Min(gr.labels)
		} else {
			to = g.newCutLabel()
		}
		nodes := 0
		for _, l := range gr.labels {
			nodes += parent.nodesOf(s, l)
			if l != to {
				c.joined[l] = to
			}
		}
		for _, n := range gr.voxels {
			c.moved[n] = to
			nodes += int(s.heads[n])
		}
		c.nodes[to] = nodes
	}
	for _, n := range freed {
		marks[n] = 0
	}
	// the added voxels: the labels they touch fall into the parts the searches from round them find
	lost := map[int32]int{}
	for _, n := range added {
		lost[c.label(s, n)] += int(s.heads[n])
	}
	seeds := map[int32][]int32{}
	for _, n := range added {
		for _, m := range s.next[s.at[n]:s.at[n+1]] {
			if marks[m] != 0 {
				continue
			}
			mark(m, markSeed)
			l := c.label(s, m)
			seeds[l] = append(seeds[l], m)
		}
	}
	for id, cut := range lost {
		g.splitIsland(s, c, id, seeds[id], marks, mark, c.nodesOf(s, id)-cut, func(int32) int32 { return g.newCutLabel() })
	}
	return c
}

// newCutLabel is a label no cut of the grid has given yet (below every island's and cutTaken's). The caller holds cutMu.
func (g *Grid) newCutLabel() int32 {
	g.cutLabel--
	return math.MinInt32/2 + g.cutLabel
}

// keepNewest makes the kept cut i the one asked last.
func (g *Grid) keepNewest(i int) {
	k := g.cuts[i]
	copy(g.cuts[i:], g.cuts[i+1:])
	g.cuts[len(g.cuts)-1] = k
}

// keepCut keeps a cut as the one asked last, in the place of the one asked least lately when the grid keeps keptCuts already.
func (g *Grid) keepCut(k keptCut) {
	if len(g.cuts) < keptCuts {
		g.cuts = append(g.cuts, k)
		return
	}
	copy(g.cuts, g.cuts[1:])
	g.cuts[len(g.cuts)-1] = k
}

// takenKey is the key of the walkable voxels a list takes, whatever their order (a sum of their numbers mixed): two lists that take
// the same voxels have the same islands.
func takenKey(taken []int32) uint64 {
	h := uint64(len(taken))
	for _, n := range taken {
		x := uint64(uint32(n)) + 0x9E3779B97F4A7C15
		x = (x ^ x>>30) * 0xBF58476D1CE4E5B9
		x = (x ^ x>>27) * 0x94D049BB133111EB
		h += x ^ x>>31
	}
	return h
}

// boxVoxel is a walkable voxel in a box and its number in the island set.
type boxVoxel struct {
	v Voxel
	n int32
}

// boxVoxelsKept is how many boxes' voxels a grid keeps (boxVoxels) before it lets them all go, and boxVoxelsMost how many voxels
// of them all (16 bytes each: 32 MB): a 36 m box holds about 13,000.
const (
	boxVoxelsKept = 4096
	boxVoxelsMost = 1 << 21
)

// boxVoxels are the walkable voxels of the island set in a box (low and high as newBoxes gives them), x then y then z, kept with
// the grid: a list's boxes mostly stand where they stood (Oasis: two 36 m boxes, 900,000 voxels to look at each). The caller holds cutMu.
func (g *Grid) boxVoxels(s *islandSet, l, h Voxel) []boxVoxel {
	key := [2]Voxel{l, h}
	if kept, ok := g.boxes[key]; ok {
		return kept
	}
	var out []boxVoxel
	for x := l.X; x <= h.X; x++ {
		for y := l.Y; y <= h.Y; y++ {
			for z := l.Z; z <= h.Z; z++ {
				v := Voxel{x, y, z}
				if !g.Walkable(v) {
					continue
				}
				if n, ok := g.voxelNumber(s, v); ok {
					out = append(out, boxVoxel{v, n})
				}
			}
		}
	}
	if g.boxes == nil || len(g.boxes) >= boxVoxelsKept || g.boxesHeld+len(out) > boxVoxelsMost {
		g.boxes, g.boxesHeld = map[[2]Voxel][]boxVoxel{}, 0
	}
	g.boxes[key] = out
	g.boxesHeld += len(out)
	return out
}

// takenVoxels are the walkable voxels the boxes take, each once, in the order the boxes and their voxels come, and their numbers.
// The caller holds cutMu.
func (g *Grid) takenVoxels(s *islandSet, shut *boxes) ([]Voxel, []int32) {
	marks := g.cutMarksFor(s)
	var walkable []Voxel
	var numbers []int32
	for i := range shut.low {
		for _, b := range g.boxVoxels(s, shut.low[i], shut.high[i]) {
			if marks[b.n] != markTaken {
				marks[b.n] = markTaken
				walkable, numbers = append(walkable, b.v), append(numbers, b.n)
			}
		}
	}
	for _, n := range numbers {
		marks[n] = 0
	}
	return walkable, numbers
}

// IslandOf is the island of the walkable voxel a position stands in; false when the
// position stands in no walkable voxel.
func (g *Grid) IslandOf(p [3]float32) (Island, bool) { return g.IslandsAround(nil).IslandOf(p) }

// VoxelIsland is the island of a walkable voxel; false for a voxel that is not walkable.
func (g *Grid) VoxelIsland(v Voxel) (Island, bool) { return g.IslandsAround(nil).VoxelIsland(v) }

// ColumnIsland is the island of the walkable voxel of a position's column nearest its height, within NearY voxels up or down
// (the reach of Nearest: the server's choice), nearest first and the higher of two as near; false for none.
func (g *Grid) ColumnIsland(p [3]float32) (Island, bool) { return g.IslandsAround(nil).ColumnIsland(p) }

// IslandOf is Grid.IslandOf under the boxes: false also where a box takes the voxel.
func (i *Islands) IslandOf(p [3]float32) (Island, bool) {
	v, ok := i.g.Locate(p)
	if !ok {
		return Island{}, false
	}
	return i.VoxelIsland(v)
}

// VoxelIsland is Grid.VoxelIsland under the boxes: false also for a voxel a box takes.
func (i *Islands) VoxelIsland(v Voxel) (Island, bool) {
	if i.shut.holds(v) {
		return Island{}, false
	}
	n, ok := i.g.voxelNumber(i.s, v)
	if !ok {
		return Island{}, false
	}
	id, nodes := i.s.island[n], 0
	if i.cut != nil {
		id = i.cut.label(i.s, n)
		nodes = i.cut.nodesOf(i.s, id)
	} else {
		nodes = i.s.nodes[id]
	}
	return Island{ID: id, Nodes: nodes, Main: i.g.OnMainIsland(v.Point())}, true
}

// ColumnIsland is Grid.ColumnIsland under the boxes: a voxel a box takes is passed over.
func (i *Islands) ColumnIsland(p [3]float32) (Island, bool) {
	v := VoxelOf(p)
	for d := 0; d <= NearY; d++ {
		for _, dy := range [2]int{d, -d} {
			if w := (Voxel{v.X, v.Y + dy, v.Z}); i.g.Walkable(w) && !i.shut.holds(w) {
				return i.VoxelIsland(w)
			}
			if d == 0 {
				break
			}
		}
	}
	return Island{}, false
}

// FindIslands finds the grid's islands now if they are not found yet, so no later ask waits for them.
func (g *Grid) FindIslands() { g.islandSet() }

func (g *Grid) islandSet() *islandSet {
	g.islandsOnce.Do(func() { g.islands = g.findIslands(nil) })
	return g.islands
}

// voxelNumber is a walkable voxel's number: its block's first number and its rank among the block's walkable voxels, by the
// brick and voxel bits of Walkable.
func (g *Grid) voxelNumber(s *islandSet, v Voxel) (int32, bool) {
	c := g.cellOf(v.key())
	if c == nil {
		return 0, false
	}
	x, y, z := v.X&63, v.Y&63, v.Z&63
	bit := (x>>4)<<4 | (z>>4)<<2 | y>>4
	base := s.base[c.index*64+bit]
	if base < 0 {
		return 0, false
	}
	words := g.blockBits(c, bit)
	brick := ((x>>2)&3)<<4 | ((z>>2)&3)<<2 | (y>>2)&3
	voxel := uint((x&3)<<4 | (z&3)<<2 | y&3)
	if words[brick]>>voxel&1 == 0 {
		return 0, false
	}
	rank := int(s.before[s.block[c.index*64+bit]+int32(brick)]) + bits.OnesCount64(words[brick]&(1<<voxel-1))
	return base + int32(rank), true
}

// blockVoxel is the voxel of a cell's block bit, brick and voxel bit.
func blockVoxel(c *Cell, bit, brick, voxel int) Voxel {
	cx, cy, cz := keyParts(c.Key)
	return Voxel{
		X: cx*64 + (bit>>4)*16 + (brick>>4&3)*4 + voxel>>4&3,
		Y: cy*64 + (bit&3)*16 + (brick&3)*4 + voxel&3,
		Z: cz*64 + (bit>>2&3)*16 + (brick>>2&3)*4 + voxel>>2&3,
	}
}

// findNext fills s.at and s.next from the walk's neighbours of every voxel (cutNeighbours, once s.back is found).
func (g *Grid) findNext(s *islandSet) {
	s.at = make([]int32, len(s.island)+1)
	s.next = make([]int32, 0, len(s.island)*4)
	g.eachWalkable(s, func(v Voxel, n int32) {
		from := len(s.next)
		g.cutNeighbours(s, v, n, func(w Voxel) {
			m, ok := g.voxelNumber(s, w)
			if ok && !slices.Contains(s.next[from:], m) { // a neighbour met again changes nothing in a search
				s.next = append(s.next, m)
			}
		})
		s.at[n+1] = int32(len(s.next))
	})
	for n := 1; n < len(s.at); n++ { // a voxel eachWalkable passed by (none in 1.74) has no neighbours
		s.at[n] = max(s.at[n], s.at[n-1])
	}
	s.next = slices.Clip(s.next)
}

// findIslands numbers the walkable voxels block by block, joins each to the voxels it steps to, and counts each island's
// nodes by the first voxel of each leaf; a voxel shut takes is joined to none and counted in none.
func (g *Grid) findIslands(shut *boxes) *islandSet {
	s := &islandSet{base: make([]int32, len(g.cells)*64), block: make([]int32, len(g.cells)*64), nodes: map[int32]int{}}
	total := int32(0)
	for _, c := range g.cells {
		for bit := range 64 {
			s.base[c.index*64+bit] = -1
			if c.top&(1<<uint(bit)) == 0 {
				continue
			}
			words := g.blockBits(c, bit)
			count := 0
			for _, w := range words {
				count += bits.OnesCount64(w)
			}
			if count > 0 && int64(total)+int64(count) < math.MaxInt32 {
				s.base[c.index*64+bit] = total
				total += int32(count)
				s.block[c.index*64+bit] = int32(len(s.before))
				sum := 0
				for _, w := range words {
					s.before = append(s.before, uint16(sum))
					sum += bits.OnesCount64(w)
				}
			}
		}
	}
	parent := make([]int32, total)
	for i := range parent {
		parent[i] = int32(i)
	}
	find := func(n int32) int32 {
		for parent[n] != n {
			parent[n] = parent[parent[n]]
			n = parent[n]
		}
		return n
	}
	if shut == nil {
		s.back = make([]uint16, total)
	}
	g.eachWalkable(s, func(v Voxel, n int32) {
		if shut.holds(v) {
			return
		}
		for i, d := range stepDirections {
			w, ok := g.step(v, d[0], d[1])
			if !ok || shut.holds(w) {
				continue
			}
			m, ok := g.voxelNumber(s, w)
			if !ok {
				continue
			}
			if s.back != nil && v.X == w.X-d[0] && v.Z == w.Z-d[1] { // v is one of w's looks back (stepNeighbours)
				for k, dy := range backLooks {
					if v.Y == w.Y+dy {
						s.back[m] |= 1 << uint(i*3+k)
					}
				}
			}
			if a, b := find(n), find(m); a != b {
				parent[max(a, b)] = min(a, b)
			}
		}
	})
	for i := range parent {
		parent[i] = find(int32(i))
	}
	s.island = parent
	if s.back != nil {
		g.findNext(s)
	}
	s.heads = make([]uint8, total)
	r := g.rd()
	for _, c := range g.cells {
		masks := g.table(c, tableMasks)
		for bit := range 64 {
			if s.base[c.index*64+bit] < 0 {
				continue
			}
			for _, item := range g.blockItems(c, bit) {
				for brick := range 64 {
					if g.blockMask(c, item)&(1<<uint(brick)) == 0 {
						continue
					}
					for _, leaf := range g.brickLeaves(c, item, brick>>4&3, brick&3, brick>>2&3) {
						mask := r.u64(masks + uint64(leaf&0x3FF)*8)
						if mask == 0 {
							continue
						}
						first := blockVoxel(c, bit, brick, bits.TrailingZeros64(mask))
						if n, ok := g.voxelNumber(s, first); ok && !shut.holds(first) {
							s.nodes[parent[n]]++
							s.heads[n]++
						}
					}
				}
			}
		}
	}
	return s
}

// eachWalkable calls f with every walkable voxel and its number, in number order.
func (g *Grid) eachWalkable(s *islandSet, f func(Voxel, int32)) {
	for _, c := range g.cells {
		for bit := range 64 {
			n := s.base[c.index*64+bit]
			if n < 0 {
				continue
			}
			for brick, w := range g.blockBits(c, bit) {
				for w != 0 {
					voxel := bits.TrailingZeros64(w)
					w &= w - 1
					f(blockVoxel(c, bit, brick, voxel), n)
					n++
				}
			}
		}
	}
}

// cutTaken is the islands under the boxes that take the voxels (takenVoxels), found from the grid's own (s): a voxel a box takes leaves its island, and the rest of
// an island the boxes touch falls into the parts the walk's step still joins. Every such part is next to a voxel a box takes, so
// searches start from each voxel next to the taken ones (the step joins both ways: stepNeighbours), a voxel at a time in turn, and
// two that meet are one; a search that runs out has found a whole part. The searches of an island stop when one alone is left
// running: that one is the rest of the island, which keeps its id and the island's nodes less the others' and the taken voxels'.
// The parts are the ones a recount of the whole set under the boxes finds (findIslands), their ids aside.
func (g *Grid) cutTaken(s *islandSet, taken []int32) *cutSet {
	c := &cutSet{moved: map[int32]int32{}, nodes: map[int32]int{}, taken: slices.Clone(taken)}
	marks := g.cutMarksFor(s)
	var touched []int32 // the voxels marked, set back to 0 on the way out so the next cut finds every mark 0
	defer func() {
		for _, n := range touched {
			marks[n] = 0
		}
	}()
	mark := func(n, m int32) {
		marks[n] = m
		touched = append(touched, n)
	}
	for _, n := range taken {
		mark(n, markTaken)
	}
	lost := map[int32]int{} // the nodes the boxes take from each island they touch
	for _, n := range taken {
		lost[s.island[n]] += int(s.heads[n])
	}
	seeds := map[int32][]int32{} // each voxel next to a taken one and not taken itself, by its island
	for _, n := range taken {
		for _, m := range s.next[s.at[n]:s.at[n+1]] {
			if marks[m] != 0 { // taken, or a seed already
				continue
			}
			mark(m, markSeed)
			seeds[s.island[m]] = append(seeds[s.island[m]], m)
		}
	}
	for id, cut := range lost {
		g.splitIsland(s, c, id, seeds[id], marks, mark, s.nodes[id]-cut, func(least int32) int32 { return -least - 1 })
	}
	return c
}

// The marks of cutTaken's voxels (Grid.cutMarks), in place of maps by voxel number (a third of a cut's time): 0 for a voxel the cut
// has not reached, markTaken for one a box takes, markSeed for one next to a taken voxel before its island's searches start, and a
// search's index + 1 for one that search found first. An island's searches meet no mark of another island's: no step joins two.
const (
	markTaken int32 = -1
	markSeed  int32 = -2
	markFreed int32 = -3 // deriveCut's freed voxels, while it joins them
	markBoth  int32 = -4 // nearestCut's voxels taken by both lists
)

// cutMarksFor is the grid's cut marks, one for each of s's walkable voxels, every one 0 (made at the first cut). Called with cutMu
// held.
func (g *Grid) cutMarksFor(s *islandSet) []int32 {
	if len(g.cutMarks) != len(s.island) {
		g.cutMarks = make([]int32, len(s.island))
	}
	return g.cutMarks
}

// partSearch is one of cutTaken's searches: the voxels it has still to step from, the voxels and nodes it has found, the least
// voxel number among them (its part's id), and whether it ran out.
type partSearch struct {
	queue  []int32
	voxels []int32
	nodes  int
	least  int32
	done   bool
}

// splitIsland runs the searches of one island from its seeds (cutTaken) and files the parts they find in c; rest is the island's
// nodes the boxes leave.
func (g *Grid) splitIsland(s *islandSet, c *cutSet, id int32, seeds []int32, marks []int32, mark func(n, m int32), rest int,
	label func(least int32) int32) {
	searches := make([]*partSearch, len(seeds))
	group := make([]int, len(seeds)) // the searches that met, joined
	find := func(i int) int {
		for group[i] != i {
			group[i] = group[group[i]]
			i = group[i]
		}
		return i
	}
	found := 0 // the voxels the searches found
	for i, n := range seeds {
		group[i] = i
		searches[i] = &partSearch{queue: []int32{n}, voxels: []int32{n}, nodes: int(s.heads[n]), least: n}
		mark(n, int32(i)+1) // the search that found it first
		found++
	}
	running := len(seeds)
	// live are the searches neither joined to another nor run out, in order: a search that joins another or runs out never runs
	// again, so a round over these takes the searches a round over all of them takes, without passing thousands of spent ones
	live := make([]int, len(seeds))
	for i := range live {
		live[i] = i
	}
	for running > 1 {
		for _, i := range live {
			sr := searches[i]
			if find(i) != i || sr.done || running <= 1 {
				continue
			}
			if len(sr.queue) == 0 {
				sr.done = true
				running--
				continue
			}
			q := sr.queue[0]
			sr.queue = sr.queue[1:]
			for _, m := range s.next[s.at[q]:s.at[q+1]] {
				if marks[m] == markTaken {
					continue
				}
				a := find(i)
				if j := marks[m]; j > 0 {
					if b := find(int(j) - 1); a != b { // the two are one part: the second's search goes on as the first's
						from, to := searches[b], searches[a]
						to.queue = append(to.queue, from.queue...)
						to.voxels = append(to.voxels, from.voxels...)
						to.nodes += from.nodes
						to.least = min(to.least, from.least)
						if !from.done {
							running--
						}
						group[b] = a
						from.queue, from.voxels = nil, nil
					}
					continue
				}
				mark(m, int32(a)+1)
				found++
				to := searches[a]
				to.queue = append(to.queue, m)
				to.voxels = append(to.voxels, m)
				to.nodes += int(s.heads[m])
				to.least = min(to.least, m)
			}
		}
		kept := live[:0]
		for _, i := range live {
			if find(i) == i && !searches[i].done {
				kept = append(kept, i)
			}
		}
		live = kept
	}
	c.flooded += found
	for i, sr := range searches {
		if find(i) != i || !sr.done {
			continue
		}
		part := label(sr.least)
		for _, n := range sr.voxels {
			c.moved[n] = part
		}
		c.nodes[part] = sr.nodes
		rest -= sr.nodes
	}
	c.nodes[id] = rest
}

// cutNeighbours is stepNeighbours of a walkable voxel and its number in s, in the same order, less the voxels with no number (which
// every cut search passes by): its looks back read from s.back, not looked at again.
func (g *Grid) cutNeighbours(s *islandSet, v Voxel, n int32, f func(Voxel)) {
	back := s.back[n]
	for i, d := range stepDirections {
		if w, ok := g.step(v, d[0], d[1]); ok {
			f(w)
		}
		for k, dy := range backLooks {
			if back&(1<<uint(i*3+k)) != 0 {
				f(Voxel{v.X - d[0], v.Y + dy, v.Z - d[1]})
			}
		}
	}
}
