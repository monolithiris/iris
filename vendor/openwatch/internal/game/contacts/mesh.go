// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import (
	"math"
	"slices"
	"sync"
)

// MeshRecord is a mesh triangle: corner and wing vertex numbers (-1: no neighbour across that edge), mask and
// surface.
type MeshRecord struct {
	A, B, C       int32
	W0, W1, W2    int32
	Mask, Surface uint16
	Number        int32 // its place in the mesh's whole list, which the BVH's leaves name (Walk)
}

// MeshNode is a BVH node (props.Node): a leaf (Count > 0) holds the triangles numbered Next to Next + Count - 1; an
// inner node splits along Axis, its left child the next node, its right child Next nodes on.
type MeshNode struct {
	Next        int32
	Axis, Count uint8
}

// meshCell is a column of a grid.
type meshCell [2]int

// meshNode is a node of the mesh's box tree: the union of its triangles' bounds; a leaf (count > 0) holds the triangles
// order[first:first+count], an inner node its first child next to it and its second at first.
type meshNode struct {
	low, high    [3]float32
	first, count int32
}

// MeshShape is a triangle mesh in its own frame (the map's mesh: the identity frame): float32 corners (a prop's
// already times its scale, as the engine's fetch multiplies them), for each triangle its corner
// and wing vertex numbers, mask and surface. The engine walks its BVH; a depth-first walk that takes every left child
// first visits the triangles in increasing number (checked on the data), so the candidates are the triangles that pass
// the box test, in number order. A sweep walks front to back instead (walkOrder). A triangle's Triangle is made when
// first needed.
type MeshShape struct {
	Vertices     []V3
	Raw          []V3 // before the scale: what the sweeps cast against
	Scale        V3
	InverseScale V3
	Mask         int
	Low, High    V3
	Walk         []MeshNode // the BVH (none: number order)

	ranks   [8][]int32 // per walk direction (walkOrder), each record's place in the walk; nil: not made yet (under mu)
	records []MeshRecord
	bounds  [][6]float32 // low x, y, z, high x, y, z per triangle (float32, exact)
	nodes   []meshNode   // the box tree over the bounds (nodes[0] the root), which the queries walk
	order   []int32      // the triangles in the tree's leaf order
	// cache and boxes are filled as they are asked for, under mu: the matches on a map share its one mesh and run at the same time
	// (four matches of the end-to-end check died here of "concurrent map writes" on 2026-10-16).
	mu    sync.RWMutex // a read shares it: a match that took it alone handed its thread over with it when others waited
	cache map[int]*Triangle
	boxes map[int]*BoxConstants
}

const (
	meshQuerySlop = 1e-3
	meshLeaf      = 4  // the most triangles in a leaf of the box tree
	meshMiddle    = 40 // below this depth the box tree splits at the median only, so it is at most meshMiddle + 32 deep
	meshDepth     = 80 // the box tree's walk stack
)

// Kind implements Geometry.
func (*MeshShape) Kind() int { return KindMesh }

// ShapeMask implements Geometry.
func (m *MeshShape) ShapeMask() int { return m.Mask }

// NewMeshShape builds a mesh from its vertices and triangles. raw is the vertices before the scale (nil: the
// same); scale is the placeable's scale ((1, 1, 1): none).
func NewMeshShape(vertices []V3, triangles []MeshRecord, mask int, raw []V3, scale V3) *MeshShape {
	if raw == nil {
		raw = vertices
	}
	m := &MeshShape{
		Vertices: vertices, Raw: raw, Scale: scale, Mask: mask, records: triangles,
		InverseScale: V3{1.0 / scale[0], 1.0 / scale[1], 1.0 / scale[2]},
		cache:        map[int]*Triangle{}, boxes: map[int]*BoxConstants{},
	}
	lowAll, highAll := V3{fltMax, fltMax, fltMax}, V3{-fltMax, -fltMax, -fltMax}
	m.bounds = make([][6]float32, len(triangles))
	for number, t := range triangles {
		pa, pb, pc := vertices[t.A], vertices[t.B], vertices[t.C]
		var low, high V3
		for k := 0; k < 3; k++ {
			low[k] = min(pa[k], pb[k], pc[k])
			high[k] = max(pa[k], pb[k], pc[k])
			lowAll[k] = min(lowAll[k], low[k])
			highAll[k] = max(highAll[k], high[k])
		}
		m.bounds[number] = [6]float32{low[0], low[1], low[2], high[0], high[1], high[2]}
	}
	m.Low, m.High = lowAll, highAll
	m.buildTree()
	return m
}

// buildTree makes the box tree the queries walk: each node split at the middle of its triangles' centres along the
// longest side of their box (at the median when they all fall on one side, and below meshMiddle). It is only a way to find the triangles whose
// bounds meet a box; which triangles a query returns, and their order, are the bounds' and the number's (Query).
func (m *MeshShape) buildTree() {
	n := len(m.records)
	m.order = make([]int32, n)
	for i := range m.order {
		m.order[i] = int32(i)
	}
	m.nodes = make([]meshNode, 0, max(1, 2*n/meshLeaf+1))
	centre := func(t int32, k int) float32 { b := &m.bounds[t]; return b[k] + b[k+3] }
	var build func(first, count, depth int) int
	build = func(first, count, depth int) int {
		index := len(m.nodes)
		m.nodes = append(m.nodes, meshNode{})
		node := meshNode{low: [3]float32{fltMax, fltMax, fltMax}, high: [3]float32{-fltMax, -fltMax, -fltMax}}
		lowC, highC := [3]float32{fltMax, fltMax, fltMax}, [3]float32{-fltMax, -fltMax, -fltMax}
		for _, t := range m.order[first : first+count] {
			b := &m.bounds[t]
			for k := 0; k < 3; k++ {
				node.low[k], node.high[k] = min(node.low[k], b[k]), max(node.high[k], b[k+3])
				c := centre(t, k)
				lowC[k], highC[k] = min(lowC[k], c), max(highC[k], c)
			}
		}
		if count <= meshLeaf {
			node.first, node.count = int32(first), int32(count)
			m.nodes[index] = node
			return index
		}
		axis := 0
		for k := 1; k < 3; k++ {
			if highC[k]-lowC[k] > highC[axis]-lowC[axis] {
				axis = k
			}
		}
		split := (lowC[axis] + highC[axis]) * 0.5
		part := m.order[first : first+count]
		left := 0
		for i, t := range part {
			if centre(t, axis) < split {
				part[i], part[left] = part[left], part[i]
				left++
			}
		}
		if left == 0 || left == count || depth >= meshMiddle { // all on one side (equal or NaN centres), or deep: the median
			slices.SortFunc(part, func(a, b int32) int {
				return cmpFloat32(centre(a, axis), centre(b, axis))
			})
			left = count / 2
		}
		build(first, left, depth+1)
		node.first = int32(build(first+left, count-left, depth+1))
		m.nodes[index] = node
		return index
	}
	if n > 0 {
		build(0, n, 0)
	}
}

func cmpFloat32(a, b float32) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// Len is the number of triangles.
func (m *MeshShape) Len() int { return len(m.records) }

// Records are the triangles.
func (m *MeshShape) Records() []MeshRecord { return m.records }

// walkOrder sorts the triangles (numbers, as Query gives them) into the order the mesh sweep walks its BVH: front
// to back, an inner node's left child first only when the sweep's delta in the mesh's frame along the node's axis is
// above 0, else its right child; a leaf's triangles in increasing number. Number order when the mesh has no BVH or its
// nodes are not a tree that holds every triangle once. Of equal fractions a sweep keeps the first walked: a disc landing
// on a vertex four triangles of a railing share kept the client's (TestALandingOnARailingKeepsTheTriangleItsClientKept).
// After glorp-doom's. shortcut: the walk's node box tests are left out; they drop no triangle whose fraction equals the
// best, so only the order of equal fractions counts, which this keeps.
func (m *MeshShape) walkOrder(numbers []int, delta V3) []int {
	if len(m.Walk) == 0 || len(numbers) < 2 {
		return numbers
	}
	direction := 0
	for k := range 3 {
		if 0 < delta[k] {
			direction |= 1 << k
		}
	}
	rank := m.rankOf(direction, &walkScratch{})
	if len(rank) == 0 {
		return numbers
	}
	slices.SortFunc(numbers, func(a, b int) int { return int(rank[a] - rank[b]) })
	return numbers
}

// walkScratch is what walkRanks needs only while it runs; PrepareWalks passes the same one for every direction, so a map's
// load makes it once a mesh, not eight times (its garbage was 50 to 210 MB a map).
type walkScratch struct{ stack, order, place []int32 }

// walkRanks is each record's place in the walk of that direction (bit k: the delta along axis k is above 0); empty,
// not nil, when the nodes are not a tree that holds every triangle number once.
func (m *MeshShape) walkRanks(direction int, scratch *walkScratch) []int32 {
	none := []int32{}
	order := scratch.order[:0] // triangle numbers in walk order
	stack := append(scratch.stack[:0], 0)
	defer func() { scratch.stack, scratch.order = stack, order }()
	for steps := 0; len(stack) > 0; steps++ {
		i := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if steps >= len(m.Walk) || i < 0 || int(i) >= len(m.Walk) {
			return none
		}
		n := m.Walk[i]
		if n.Count > 0 {
			for k := range int32(n.Count) {
				order = append(order, n.Next+k)
			}
			continue
		}
		if n.Axis > 2 {
			return none
		}
		if direction>>n.Axis&1 != 0 {
			stack = append(stack, i+n.Next, i+1) // the left child comes off the stack first
		} else {
			stack = append(stack, i+1, i+n.Next)
		}
	}
	place := slices.Grow(scratch.place[:0], len(order))[:len(order)]
	scratch.place = place
	for i := range place {
		place[i] = -1
	}
	for at, number := range order {
		if number < 0 || int(number) >= len(place) || place[number] >= 0 {
			return none
		}
		place[number] = int32(at)
	}
	rank := make([]int32, len(m.records))
	for i, r := range m.records {
		if r.Number < 0 || int(r.Number) >= len(place) {
			return none
		}
		rank[i] = place[r.Number]
	}
	return rank
}

// PrepareWalks makes the walk order of every direction now, which walkOrder otherwise makes on the first sweep each way. A match
// may sweep the mesh meanwhile (collision.Library.prepareWalks).
func (m *MeshShape) PrepareWalks() {
	if len(m.Walk) == 0 {
		return
	}
	var scratch walkScratch
	for direction := range m.ranks {
		m.rankOf(direction, &scratch)
	}
}

// rankOf is the walk order of a direction, made now when no one made it yet. It is made outside mu: a big mesh takes ~8 ms a
// direction, and every match on the map takes mu for each triangle it queries (a match's load held a running match's tick
// 55 ms, 2026-12-01). Two that make it at once make the same order; the first stored is kept.
func (m *MeshShape) rankOf(direction int, scratch *walkScratch) []int32 {
	m.mu.RLock()
	rank := m.ranks[direction]
	m.mu.RUnlock()
	if rank != nil {
		return rank
	}
	rank = m.walkRanks(direction, scratch)
	m.mu.Lock()
	if m.ranks[direction] == nil {
		m.ranks[direction] = rank
	}
	rank = m.ranks[direction]
	m.mu.Unlock()
	return rank
}

// RawCorners are the corners of a triangle before the scale.
func (m *MeshShape) RawCorners(number int) []V3 {
	t := m.records[number]
	return []V3{m.Raw[t.A], m.Raw[t.B], m.Raw[t.C]}
}

// Triangle is the engine's triangle of that number.
func (m *MeshShape) Triangle(number int) *Triangle {
	m.mu.RLock()
	t, ok := m.cache[number]
	m.mu.RUnlock()
	if ok {
		return t
	}
	r := m.records[number]
	v := m.Vertices
	corners := [3]V3{v[r.A], v[r.B], v[r.C]}
	var wings [3]V3
	for k, w := range [3]int32{r.W0, r.W1, r.W2} {
		if w >= 0 {
			wings[k] = v[w]
		} else {
			wings[k] = corners[(k+2)%3]
		}
	}
	t = NewTriangle(corners, wings, [3]bool{r.W0 >= 0, r.W1 >= 0, r.W2 >= 0}, number, int(r.Surface), int(r.Mask))
	m.mu.Lock()
	if made, ok := m.cache[number]; ok { // another match made it since: everybody holds the same one
		t = made
	} else {
		m.cache[number] = t
	}
	m.mu.Unlock()
	return t
}

// Query is the triangles the engine's BVH query returns for a box: mask & category and the
// exact triangle-box test, in number order. The box is in float64 because the sweeps hand it
// over unrounded.
func (m *MeshShape) Query(low, high [3]float64, category int) []int {
	return m.QueryAppend(nil, low, high, category)
}

// QueryAppend is Query appending to out (a caller's buffer, so a sweep allocates nothing). The box tree gives the
// triangles whose bounds may meet the box; the triangles that pass are put in number order at the end.
func (m *MeshShape) QueryAppend(out []int, low, high [3]float64, category int) []int {
	return m.queryNear(out, low, high, category, nil, false)
}

// queryNear is QueryAppend of a sweep, which also leaves out the triangles and the tree's nodes its swept capsule cannot
// meet (near, in the mesh's unscaled frame; nil: none left out). Those the sweep could not hit, so its result is the same.
// With bounds it gives every triangle of the category whose bounds meet the box: all that a query of any box inside can give.
func (m *MeshShape) queryNear(out []int, low, high [3]float64, category int, near *sweptCapsule, bounds bool) []int {
	start := len(out)
	nodesNear := near != nil && m.Scale == (V3{1, 1, 1}) // the tree's boxes are of the scaled corners
	lx, ly, lz := low[0]-meshQuerySlop, low[1]-meshQuerySlop, low[2]-meshQuerySlop
	hx, hy, hz := high[0]+meshQuerySlop, high[1]+meshQuerySlop, high[2]+meshQuerySlop
	if len(m.nodes) == 0 {
		return out
	}
	var stack [meshDepth]int32
	top := 1 // stack[0] is the root, 0
	for top > 0 {
		top--
		node := &m.nodes[stack[top]]
		if float64(node.low[0]) > hx || float64(node.high[0]) < lx || float64(node.low[1]) > hy ||
			float64(node.high[1]) < ly || float64(node.low[2]) > hz || float64(node.high[2]) < lz {
			continue
		}
		if nodesNear {
			var centre [3]float64
			var sizeSq float64
			for k := 0; k < 3; k++ {
				centre[k] = (float64(node.low[k]) + float64(node.high[k])) * 0.5
				d := float64(node.high[k]) - float64(node.low[k])
				sizeSq += d * d
			}
			if !near.mayMeetSphere(centre, math.Sqrt(sizeSq)*0.5) {
				continue
			}
		}
		if node.count == 0 {
			if top+2 > len(stack) {
				panic("contacts: the mesh's box tree is deeper than its walk stack")
			}
			stack[top], stack[top+1] = node.first, stack[top]+1
			top += 2
			continue
		}
		for _, t := range m.order[node.first : node.first+node.count] {
			number := int(t)
			b := &m.bounds[number]
			if float64(b[0]) > hx || float64(b[3]) < lx || float64(b[1]) > hy || float64(b[4]) < ly {
				continue
			}
			if float64(b[2]) > hz || float64(b[5]) < lz || int(m.records[number].Mask)&category == 0 {
				continue
			}
			if bounds || m.inBox(number, low, high, near) {
				out = append(out, number)
			}
		}
	}
	slices.Sort(out[start:])
	return out
}

// queryAmong is queryNear for a box inside the one numbers was queried with (bounds, the same category): it tests those alone.
func (m *MeshShape) queryAmong(out, numbers []int, low, high [3]float64, near *sweptCapsule) []int {
	lx, ly, lz := low[0]-meshQuerySlop, low[1]-meshQuerySlop, low[2]-meshQuerySlop
	hx, hy, hz := high[0]+meshQuerySlop, high[1]+meshQuerySlop, high[2]+meshQuerySlop
	for _, number := range numbers {
		b := &m.bounds[number]
		if float64(b[0]) > hx || float64(b[3]) < lx || float64(b[1]) > hy || float64(b[4]) < ly || float64(b[2]) > hz || float64(b[5]) < lz {
			continue
		}
		if m.inBox(number, low, high, near) {
			out = append(out, number)
		}
	}
	return out
}

// inBox is queryNear's test of a triangle whose bounds meet the box: near may meet it (nil: any) and the exact triangle-box test.
func (m *MeshShape) inBox(number int, low, high [3]float64, near *sweptCapsule) bool {
	r := m.records[number]
	if near != nil && !near.mayMeet([]V3{m.Raw[r.A], m.Raw[r.B], m.Raw[r.C]}) {
		return false
	}
	p0, p1, p2 := m.Vertices[r.A], m.Vertices[r.B], m.Vertices[r.C]
	m.mu.RLock()
	constants := m.boxes[number]
	m.mu.RUnlock()
	if constants == nil {
		constants = NewBoxConstants(p0, p1, p2) // two that make it at once make the same
		m.mu.Lock()
		m.boxes[number] = constants
		m.mu.Unlock()
	}
	return TriangleBox(p0, p1, p2, low, high, constants)
}

// to64 widens a float32 box corner.
func to64(a V3) [3]float64 { return [3]float64{float64(a[0]), float64(a[1]), float64(a[2])} }

// overlaps reports whether two fat AABBs meet: no sign bit in (a.high - b.low) | (b.high - a.low)
// . The float64 difference of two float32 values has the float32 difference's sign, -0.0
// included.
func overlaps(aLow, aHigh, bLow, bHigh [3]float64) bool {
	for k := 0; k < 3; k++ {
		d := aHigh[k] - bLow[k]
		if d < 0 || (d == 0 && math.Signbit(d)) {
			return false
		}
		d = bHigh[k] - aLow[k]
		if d < 0 || (d == 0 && math.Signbit(d)) {
			return false
		}
	}
	return true
}

// localBoxIdentity is a box through the identity transform: centre and half extents, then back.
func localBoxIdentity(low, high V3) (V3, V3) {
	centre := scale(add(low, high), 0.5)
	half := scale(sub(high, low), 0.5)
	return sub(centre, half), add(half, centre)
}

func absoluteColumns(rotation Quat) [3]V3 {
	c := columns(rotation)
	return [3]V3{absVec(c[0]), absVec(c[1]), absVec(c[2])}
}

// localBox is a box through a transform: the centre turned and moved, the half extents through
// the absolute rotation matrix.
func localBox(low, high, translation V3, rotation Quat, absolute [3]V3) (V3, V3) {
	c0, c1, c2 := absolute[0], absolute[1], absolute[2]
	centre := add(rotate(rotation, scale(add(low, high), 0.5)), translation)
	h := scale(sub(high, low), 0.5)
	hx, hy, hz := h[0], h[1], h[2]
	extent := V3{
		float32(float32(hy*c1[0])+float32(hx*c0[0])) + float32(hz*c2[0]),
		float32(float32(hy*c1[1])+float32(hx*c0[1])) + float32(hz*c2[1]),
		float32(float32(hy*c1[2])+float32(hx*c0[2])) + float32(hz*c2[2]),
	}
	return sub(centre, extent), add(extent, centre)
}

// inverseFrame is the translation and rotation of a body frame's inverse, as the mesh contact builds it
// : the conjugate, and 0 - the translation turned by it.
func inverseFrame(f Body) (V3, Quat) {
	conjugate := Quat{-f.Q[0], -f.Q[1], -f.Q[2], f.Q[3]}
	turned := rotate(conjugate, f.T)
	return V3{zeroMinus(turned[0]), zeroMinus(turned[1]), zeroMinus(turned[2])}, conjugate
}

const staticMargin = margin // Unverified: the map's shapes are made with the default shape def (margin 0.1)

// margin is the capsule shape's margin (shape +0x80, shape def +0x40).
const margin float32 = 0.100000001

// loose is how much too big a mesh contact's box may get before it is gathered again.
const loose = margin * 4.0

// identityFrame is IdentityFrame, made once.
var identityFrame = IdentityFrame()

// shapeAABBAt is a shape's AABB in the world (: polytope, capsule,
// sphere; a mesh's box through the frame like, unverified for rotated props), with the frame's
// matrix at hand (Matrix of frame, identityFrame for none).
func shapeAABBAt(g Geometry, frame *Body, m Frame) (V3, V3) {
	c0, c1, c2, t := m.C[0], m.C[1], m.C[2], m.T
	switch geo := g.(type) {
	case *Hull:
		low, high := V3{fltMax, fltMax, fltMax}, V3{-fltMax, -fltMax, -fltMax}
		for _, p := range geo.Vertices {
			x, y, z := p[0], p[1], p[2]
			for k := 0; k < 3; k++ {
				w := float32(float32(x*c0[k])+float32(y*c1[k])) + float32(z*c2[k])
				low[k] = minps(low[k], w)
				high[k] = maxps(high[k], w)
			}
		}
		lo := V3{float32(low[0]-skin) + t[0], float32(low[1]-skin) + t[1], float32(low[2]-skin) + t[2]}
		return lo, V3{float32(skin+high[0]) + t[0], float32(skin+high[1]) + t[1], float32(skin+high[2]) + t[2]}
	case *Capsule:
		a, b := transform(geo.A, m), transform(geo.B, m)
		r := geo.Radius
		return V3{minps(a[0], b[0]) - r, minps(a[1], b[1]) - r, minps(a[2], b[2]) - r},
			V3{maxps(a[0], b[0]) + r, maxps(a[1], b[1]) + r, maxps(a[2], b[2]) + r}
	case *Sphere:
		c := transform(geo.Centre, m)
		r := geo.Radius
		return V3{c[0] - r, c[1] - r, c[2] - r}, V3{c[0] + r, c[1] + r, c[2] + r}
	case *MeshShape:
		// A mesh's box is its BVH root's: the triangles' box grown by their 1 cm radius (the running
		// client's boxes of the Practice Range's meshes are so, measured).
		low := V3{geo.Low[0] - skin, geo.Low[1] - skin, geo.Low[2] - skin}
		high := V3{geo.High[0] + skin, geo.High[1] + skin, geo.High[2] + skin}
		if frame == nil {
			return low, high
		}
		return localBox(low, high, frame.T, frame.Q, absoluteColumns(frame.Q))
	}
	panic("contacts: unknown geometry")
}

// StaticShape is a shape of the map as the broadphase keeps it: the geometry in its body's frame (nil: the
// identity), its AABB grown by the margin (the proxy's fat AABB) and its place in proxy order (the order the
// world made its shapes in, unverified: the chunk's polytopes, its mesh, then the props as placed).
type StaticShape struct {
	Geometry Geometry
	Kind     int
	Frame    *Body
	Order    int
	Mask     int
	FatLow   V3
	FatHigh  V3
	// Dynamic is a shape put in by SetObstacles, made again at each of its calls: another character's body or a map
	// object's shape (NewObstacleShape).
	Dynamic bool
	// Character is another character's body (SetObstacles' capsules), not a map object's shape: the client's character
	// solve writes the byte +29 of a contact plane as "the other shape's kind byte +168 is 2"
	// , and only the character controller's shape adder (from, called by the controller's
	// creation) sets that kind 2; a rigid body's adder sets 1 (CODE, after commit
	// c6a7e5c6 internal/game/contacts/mesh.go). The roll's contact step reads it (mover/roll.go).
	Character bool
	// Friendly is a character's body of the same soft-collision group (Obstacle.Friendly): bounded separation, no sweep stop and
	// no velocity clipping.
	Friendly bool
	// Owner is the entity of the map object that carries a body standing on the shape (0: none) and Node the bone the shape hangs on.
	Owner, Node uint32
	// Body is the rotation of the frame the client's collision body of the shape stands in when it is not Frame's: a part hung on a
	// node of the object whose pose turns it against the object's frame (a door's leaf that the opening clip folds down). The
	// client's bodies of an object's parts are its nodes' (the part's points in the node's frame, the body at the node's matrix), so
	// what it keeps in the body's frame is in this one. nil: Frame's.
	Body *Quat
	// Entity is a character shape's entity (Obstacle.Entity).
	Entity uint32
	// Prop is the shape of a breakable prop that stands still (no route, no riders): it goes from the world only when the prop
	// breaks (the mover's flight to a point on it stops then, mover.pullGroundLost).
	Prop bool
	// Breakable is the shape of a standing breakable prop, moving or not.
	Breakable bool
	// Unscened is Breakable for a prop none of whose shapes is of the scene category (a railing, a fence: collision.Scene).
	Unscened bool

	matrix   Frame
	inverseT V3
	inverseQ Quat
	absolute [3]V3
}

// NewStaticShape makes a shape of the map. frame is nil for the identity.
func NewStaticShape(g Geometry, frame *Body, order int) *StaticShape {
	s := staticShapeOf(g, frame, order)
	return &s
}

// staticShapeOf is NewStaticShape's shape by value.
func staticShapeOf(g Geometry, frame *Body, order int) StaticShape {
	s := StaticShape{Geometry: g, Kind: g.Kind(), Order: order, Mask: g.ShapeMask()}
	if frame != nil {
		f := *frame
		s.Frame = &f
		s.matrix = Matrix(f.T, f.Q)
		s.inverseT, s.inverseQ = inverseFrame(f)
		s.absolute = absoluteColumns(s.inverseQ)
	}
	at := identityFrame
	if s.Frame != nil {
		at = s.matrix
	}
	low, high := shapeAABBAt(g, s.Frame, at)
	m := staticMargin
	s.FatLow = V3{low[0] - m, low[1] - m, low[2] - m}
	s.FatHigh = V3{high[0] + m, high[1] + m, high[2] + m}
	return s
}

// AABB is the shape's box without the broadphase margin: the box the engine keeps for it.
func (s *StaticShape) AABB() (low, high V3) {
	m := staticMargin
	return V3{s.FatLow[0] + m, s.FatLow[1] + m, s.FatLow[2] + m}, V3{s.FatHigh[0] - m, s.FatHigh[1] - m, s.FatHigh[2] - m}
}

// StaticWorld is the map's static shapes in proxy order, with a grid over their fat AABBs for the broadphase.
type StaticWorld struct {
	Shapes []*StaticShape
	huge   []*StaticShape
	grid   map[meshCell][]*StaticShape
	// pushes are the last push-outs' answers (PushOut), under pushMu: one map's world serves every match on that map
	pushMu  sync.Mutex
	pushes  [pushKept]pushAnswer
	pushSet int
}

const (
	worldCell = 4.0
	worldHuge = 1024 // a shape over more cells than this is a candidate of every query (the map's mesh)
)

// NewStaticWorld builds the grid over the shapes.
func NewStaticWorld(shapes []*StaticShape) *StaticWorld {
	w := &StaticWorld{Shapes: shapes, grid: map[meshCell][]*StaticShape{}}
	for _, s := range shapes {
		lo, hi := s.FatLow, s.FatHigh
		first, last := worldCellOf(float64(lo[0])), worldCellOf(float64(hi[0]))
		firstJ, lastJ := worldCellOf(float64(lo[2])), worldCellOf(float64(hi[2]))
		if (last-first+1)*(lastJ-firstJ+1) > worldHuge {
			w.huge = append(w.huge, s)
			continue
		}
		for i := first; i <= last; i++ {
			for j := firstJ; j <= lastJ; j++ {
				w.grid[meshCell{i, j}] = append(w.grid[meshCell{i, j}], s)
			}
		}
	}
	return w
}

// PrepareWalks makes the walk orders of the world's meshes (MeshShape.PrepareWalks). The map's load does it, off the match's
// tick: a Doomfist's first Seismic Slam on Eichenwalde made them in its finder's sweeps, 23 ms of one command.
func (w *StaticWorld) PrepareWalks() {
	if w == nil {
		return
	}
	for _, s := range w.Shapes {
		if mesh, ok := s.Geometry.(*MeshShape); ok {
			mesh.PrepareWalks()
		}
	}
}

func worldCellOf(x float64) int { return int(math.Floor(x / worldCell)) }

// Query is the shapes whose fat AABB meets the box, in proxy order. The box is float64 because the probe's sweep
// hands it over unrounded.
func (w *StaticWorld) Query(low, high [3]float64) []*StaticShape {
	return w.QueryAppend(nil, low, high)
}

// QueryAppend is Query appending to out. A shape over several cells is met in the first cell of the query's range it
// covers only (the order the cells are walked in, so equal orders keep the order they were met in).
func (w *StaticWorld) QueryAppend(out []*StaticShape, low, high [3]float64) []*StaticShape {
	start := len(out)
	for _, s := range w.huge {
		if overlaps(low, high, to64(s.FatLow), to64(s.FatHigh)) {
			out = append(out, s)
		}
	}
	firstI, lastI := worldCellOf(low[0])-1, worldCellOf(high[0])+1
	firstJ, lastJ := worldCellOf(low[2])-1, worldCellOf(high[2])+1
	for i := firstI; i <= lastI; i++ {
		for j := firstJ; j <= lastJ; j++ {
			for _, s := range w.grid[meshCell{i, j}] {
				if max(worldCellOf(float64(s.FatLow[0])), firstI) != i || max(worldCellOf(float64(s.FatLow[2])), firstJ) != j {
					continue // met in an earlier cell of the query
				}
				if overlaps(low, high, to64(s.FatLow), to64(s.FatHigh)) {
					out = append(out, s)
				}
			}
		}
	}
	slices.SortStableFunc(out[start:], func(a, b *StaticShape) int { return a.Order - b.Order })
	return out
}
