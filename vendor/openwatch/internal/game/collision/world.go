// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"container/list"
	"math"
	"slices"
	"sync"
	"sync/atomic"

	"openwatch/internal/game/contacts"
)

const (
	cell        = 2.0  // metres per grid column
	cellCache   = 1024 // columns kept as ready triangle lists
	large       = 4096 // a triangle over more columns than this is checked by every query instead
	edgeInside  = 1e-7 // tolerance of the inside test, so a point on a seam between two triangles hits one
	probeNormal = 1e-9
)

// Triangle9 is a ground-probe triangle's corners: a, b, c.
type Triangle9 = [9]float64

// triangle is a triangle as the queries use it.
// triangle is a collision triangle of the grid: its corners, its bounds (float32, rounded outward: a cull, never a
// hit test), its mask and surface and its number. The plane is computed when a query needs it (plane): a map holds
// half a million of these once the shots' hull is kept, so the struct stays small.
type triangle struct {
	ax, ay, az, bx, by, bz, cx, cy, cz float64
	minX, maxX, minY, maxY, minZ, maxZ float32
	mask, surface                      uint16
	number                             int32
}

// stops says whether the triangle stops the category.
func (t *triangle) stops(category int) bool {
	if category&everyOf != 0 {
		return int(t.mask)|everyOf == int(t.mask)|category
	}
	return int(t.mask)&category != 0
}

// plane is the triangle's unit normal and offset (d = n . a); zero for a degenerate triangle, which no ray meets.
func (t *triangle) plane() (nx, ny, nz, d float64) {
	ux, uy, uz := t.bx-t.ax, t.by-t.ay, t.bz-t.az
	vx, vy, vz := t.cx-t.ax, t.cy-t.ay, t.cz-t.az
	nx, ny, nz = uy*vz-uz*vy, uz*vx-ux*vz, ux*vy-uy*vx
	length := math.Sqrt(nx*nx + ny*ny + nz*nz)
	if length < 1e-12 {
		return 0, 0, 0, 0
	}
	nx, ny, nz = nx/length, ny/length, nz/length
	return nx, ny, nz, nx*t.ax + ny*t.ay + nz*t.az
}

// below and above are a bound rounded outward to float32.
func below(v float64) float32 {
	f := float32(v)
	if float64(f) > v {
		return math.Nextafter32(f, float32(math.Inf(-1)))
	}
	return f
}

func above(v float64) float32 {
	f := float32(v)
	if float64(f) < v {
		return math.Nextafter32(f, float32(math.Inf(1)))
	}
	return f
}

// Ground is what the mover's probe found: the height of the hit, the surface's upward normal and its flags.
type Ground struct {
	Y       float64
	Normal  [3]float64
	Plane   [4]float64
	Surface int
	Mask    int
	// Owner is the entity of the object that carries a body standing on this ground (0: the map itself).
	Owner uint32
	Part  int
}

func newGround(y float64, t *triangle) Ground {
	nx, ny, nz, d := t.plane()
	if ny < 0 { // the shapes are two-sided: the normal faces the side the ray came from
		nx, ny, nz, d = -nx, -ny, -nz, -d
	}
	return Ground{Y: y, Normal: [3]float64{nx, ny, nz}, Plane: [4]float64{nx, ny, nz, d}, Surface: int(t.surface), Mask: int(t.mask)}
}

// GroundAt is a ground point with its surface's normal (the probe's disc).
func GroundAt(point, normal [3]float64, surface int) Ground {
	return Ground{
		Y: point[1], Normal: normal, Surface: surface, Mask: Mover,
		Plane: [4]float64{normal[0], normal[1], normal[2], normal[0]*point[0] + normal[1]*point[1] + normal[2]*point[2]},
	}
}

type columnKey [2]int

// Overlay is a layer of shapes over a map that belongs to one match (its objects: the walls that stand now, the doors that are
// shut, the props, the cart where it has got to). The rays and the ground probes of a World with an overlay meet it as they meet the
// map; the character's contacts get its shapes separately (contacts.Obstacle).
type Overlay interface {
	// Ray is the distance to the first face of the overlay's shapes along a ray within length that stops the category.
	Ray(origin, direction [3]float64, length float64, category int) (float64, TriInfo, bool)
}

// BoxOverlay is an overlay that can say at once that none of its shapes stands in a box (World.NearBox).
type BoxOverlay interface {
	NearBox(low, high [3]float64, category int) bool
}

// GroundOverlay is an overlay whose ground probe meets more than its Ray does (the match's made entities).
type GroundOverlay interface {
	GroundRay(origin, direction [3]float64, length float64, category int) (float64, TriInfo, bool)
}

// World is the map's collision with, for a match, an overlay of its objects. The heavy data is shared by the views of one map.
type World struct {
	*worldData
	overlay Overlay
	// pins are the columns a pinned view has asked (Pinned), nil for a view the goroutines share.
	pins *[pinCount]pinnedColumn
}

// WithOverlay is a view of the world that sees the overlay as well; the map's data is shared.
func (w *World) WithOverlay(o Overlay) *World {
	if w == nil {
		return nil
	}
	return &World{worldData: w.worldData, overlay: o}
}

// Pinned is a view of the world, with its overlay, for one goroutine at a time: it keeps the columns it asks (stopping) for its own
// use, without the lock of the cache the views share. A column's triangles are the map's, which nothing changes after NewWorld,
// so its answers are the shared view's.
func (w *World) Pinned() *World {
	if w == nil {
		return nil
	}
	return &World{worldData: w.worldData, overlay: w.overlay, pins: new([pinCount]pinnedColumn)}
}

// pinCount is how many columns a pinned view keeps: those of a 32 by 32 window of columns each have their own place (pinOf).
const pinCount = 1024

// pinnedColumn is a column a pinned view keeps, of one category.
type pinnedColumn struct {
	key columnKey
	set bool
	s   stopping
}

// pinOf is where a pinned view keeps a column.
func pinOf(i, j int) int { return (i&31)<<5 | j&31 }

// worldData is triangles on a grid of vertical columns, and the engine's shapes for the character's contacts.
type worldData struct {
	Name string
	// Lowest is the lowest corner of any triangle (0 with none).
	Lowest float64

	engine *contacts.StaticWorld
	tris   []triangle
	grid   map[columnKey][]int32
	big    []int32 // triangles too big for the grid (catch planes)
	bigTri []*triangle
	solids []Solid // the map's out-of-world solids; none in a stand-in world

	castOnce   sync.Once
	castEngine *contacts.StaticWorld

	mu      sync.RWMutex                // guards columns, order and the entries' stops; every match on the map asks at once, so a hit shares it
	columns map[columnKey]*list.Element // of order
	order   *list.List                  // the columns by age, a used one spared once when its turn to go comes (columnEntry.used)
	// found are columns of the map above, each in its own place (foundOf), to find without mu: a column that is made waits for
	// mu, and every reader that comes behind it waits too, on every match of the map. Written under mu.
	found [foundSide * foundSide]atomic.Pointer[columnEntry]
}

// foundSide is the side of the window of columns that each have their own place in worldData.found: 256 m. Two columns that share a place read mu in turns.
const foundSide = 128

// foundOf is where worldData.found has a column.
func foundOf(key columnKey) int { return (key[0]&(foundSide-1))*foundSide + key[1]&(foundSide-1) }

type columnEntry struct {
	key  columnKey
	tris []*triangle
	// stops are the column's triangles that stop a category, one entry per category asked so far (World.stopping). A list is not
	// changed once it is here: a new category brings a new list, under the world's mu.
	stops atomic.Pointer[[]stopping]
	used  atomic.Bool // asked since the eviction last passed it
}

// stopping is a column's triangles that stop a category (mask & category != 0) in the column's order, and their ray keys. A query
// skipped every other triangle first, at no cost to what it found: the Practice Range's columns hold up to 2506 triangles, and less
// than half of them stop a mover (the training bots' way search on the tick, test server 2026-11-24).
type stopping struct {
	category int
	tris     []*triangle
	keys     []rayKey // tris[n]'s at n
	// buckets[b] are the numbers n, ascending, of the triangles whose heights reach slab first+b (slabOf): a query within the
	// heights of one slab reads those alone, in the column's order, and every triangle it leaves out lies wholly above or under
	// it (floor is monotonic). nil: the column is too tall for buckets (more than maxSlabs), and a query reads every triangle.
	first   int
	buckets [][]int32
}

const (
	slab     = 1.0  // metres of height per bucket of a column's triangles (stopping.buckets)
	maxSlabs = 4096 // the most buckets a column keeps
)

// slabOf is the bucket of a height, and false for one out of the buckets' range (NaN, the infinities, or far off any map).
func slabOf(y float64) (int, bool) {
	if !(y > -1e6 && y < 1e6) {
		return 0, false
	}
	return int(math.Floor(y / slab)), true
}

// slabs is the range of buckets that heights low to high reach, and false when a query must read every triangle instead.
func (s *stopping) slabs(low, high float64) (int, int, bool) {
	a, okA := slabOf(low)
	b, okB := slabOf(high)
	if s.buckets == nil || !okA || !okB || a > b {
		return 0, 0, false
	}
	return max(a-s.first, 0), min(b-s.first, len(s.buckets)-1), true
}

// bucket fills the buckets of a column's triangles (stopping.buckets).
func (s *stopping) bucket() {
	if len(s.keys) == 0 {
		return
	}
	lo, hi := math.MaxInt, math.MinInt
	for _, k := range s.keys {
		a, okA := slabOf(float64(k.minY))
		b, okB := slabOf(float64(k.maxY))
		if !okA || !okB {
			return
		}
		lo, hi = min(lo, a), max(hi, b)
	}
	if hi-lo >= maxSlabs {
		return
	}
	s.first, s.buckets = lo, make([][]int32, hi-lo+1)
	var few [64]int32 // on the stack for a column of up to 64 slabs
	counts, all := append(few[:0], make([]int32, hi-lo+1)...), 0
	for _, k := range s.keys {
		a, _ := slabOf(float64(k.minY))
		b, _ := slabOf(float64(k.maxY))
		all += b - a + 1
		for at := a; at <= b; at++ {
			counts[at-lo]++
		}
	}
	room := make([]int32, all) // of every bucket, not one block for each
	for b, n := range counts {
		s.buckets[b], room = room[:0:n], room[n:]
	}
	for n, k := range s.keys {
		a, _ := slabOf(float64(k.minY))
		b, _ := slabOf(float64(k.maxY))
		for at := a; at <= b; at++ {
			s.buckets[at-lo] = append(s.buckets[at-lo], int32(n))
		}
	}
}

// rayKey is what a ray's scan asks of a triangle before it tests it (rayQuery.scan): a copy of its heights and number, side by side
// for the column (the triangles lie 104 bytes apart in no order). A triangle does not change after NewWorld.
type rayKey struct {
	minY, maxY float32
	number     int32
}

// NewWorld builds the probe's grid. masks and surfaces may be nil (every triangle stops the mover and is ground).
// engine may be nil: the loose triangles then become one mesh for the engine (stand-in worlds).
func NewWorld(triangles []Triangle9, masks, surfaces []uint16, name string, engine *contacts.StaticWorld) *World {
	w := &World{worldData: &worldData{Name: name, grid: map[columnKey][]int32{}, columns: map[columnKey]*list.Element{}, order: list.New()}}
	count := len(triangles)
	if masks == nil { // a stand-in world's triangles stop the bodies and the shots alike
		masks = make([]uint16, count)
		for i := range masks {
			masks[i] = Kept
		}
	}
	if surfaces == nil {
		surfaces = make([]uint16, count)
	}
	w.tris = make([]triangle, count)
	lowest := math.Inf(1)
	for number, t := range triangles {
		ax, ay, az, bx, by, bz, cx, cy, cz := t[0], t[1], t[2], t[3], t[4], t[5], t[6], t[7], t[8]
		w.tris[number] = triangle{
			minX: below(min(ax, bx, cx)), maxX: above(max(ax, bx, cx)), minY: below(min(ay, by, cy)), maxY: above(max(ay, by, cy)),
			minZ: below(min(az, bz, cz)), maxZ: above(max(az, bz, cz)),
			ax: ax, ay: ay, az: az, bx: bx, by: by, bz: bz, cx: cx, cy: cy, cz: cz,
			mask: masks[number], surface: surfaces[number], number: int32(number),
		}
		lowest = min(lowest, ay, by, cy)
		firstI, lastI := int(math.Floor(min(ax, bx, cx)/cell)), int(math.Floor(max(ax, bx, cx)/cell))
		firstJ, lastJ := int(math.Floor(min(az, bz, cz)/cell)), int(math.Floor(max(az, bz, cz)/cell))
		if (lastI-firstI+1)*(lastJ-firstJ+1) > large {
			w.big = append(w.big, int32(number))
			continue
		}
		for i := firstI; i <= lastI; i++ {
			for j := firstJ; j <= lastJ; j++ {
				w.grid[columnKey{i, j}] = append(w.grid[columnKey{i, j}], int32(number))
			}
		}
	}
	if count > 0 {
		w.Lowest = lowest
	}
	for _, n := range w.big {
		w.bigTri = append(w.bigTri, &w.tris[n]) // shared by every column
	}
	if engine == nil { // loose triangles (stand-in worlds): one mesh
		var shapes []*contacts.StaticShape
		if count > 0 {
			shapes = []*contacts.StaticShape{contacts.NewStaticShape(SoupMesh(triangles, masks, surfaces), nil, 0)}
		}
		engine = contacts.NewStaticWorld(shapes)
	}
	w.engine = engine
	return w
}

// Len is the number of triangles.
func (w *World) Len() int { return len(w.tris) }

// Engine is the engine's shapes of the map.
func (w *World) Engine() *contacts.StaticWorld { return w.engine }

// CastEngine is the map's triangles, every category's, as one mesh for the engine's sweeps (the blink's attempts, which sweep
// in the shots' category: the character's engine, Engine, keeps the triangles a body meets and leaves the shots' detailed hull
// out). The load makes it (Library.loadContained) and the views of the map share it; the overlay's objects are not in it (after
// commit c6a7e5c6 internal/game/collision/world.go).
func (w *World) CastEngine() *contacts.StaticWorld {
	if w == nil {
		return nil
	}
	w.castOnce.Do(func() {
		triangles := make([]Triangle9, len(w.tris))
		masks, surfaces := make([]uint16, len(w.tris)), make([]uint16, len(w.tris))
		for n := range w.tris {
			t := &w.tris[n]
			triangles[n] = Triangle9{t.ax, t.ay, t.az, t.bx, t.by, t.bz, t.cx, t.cy, t.cz}
			masks[n], surfaces[n] = t.mask, t.surface
		}
		var shapes []*contacts.StaticShape
		if len(triangles) > 0 {
			shapes = []*contacts.StaticShape{contacts.NewStaticShape(SoupMesh(triangles, masks, surfaces), nil, 0)}
		}
		w.castEngine = contacts.NewStaticWorld(shapes)
	})
	return w.castEngine
}

// stopping is the triangles of a grid column that stop category, in the column's order, made on the first ask.
func (w *World) stopping(i, j, category int) stopping {
	if w.pins == nil {
		return w.sharedStopping(i, j, category)
	}
	p := &w.pins[pinOf(i, j)]
	if !p.set || p.key != (columnKey{i, j}) || p.s.category != category {
		*p = pinnedColumn{key: columnKey{i, j}, set: true, s: w.sharedStopping(i, j, category)}
	}
	return p.s
}

// sharedStopping is stopping from the cache the views share.
func (w *World) sharedStopping(i, j, category int) stopping {
	key := columnKey{i, j}
	place := &w.found[foundOf(key)]
	e := place.Load()
	if e == nil || e.key != key {
		e = nil
		w.mu.RLock()
		if found, ok := w.columns[key]; ok {
			e = found.Value.(*columnEntry)
			place.Store(e)
		}
		w.mu.RUnlock()
	}
	if e != nil {
		if s, ok := e.stop(category); ok {
			if !e.used.Load() { // the matches share the entry: written only when it changes
				e.used.Store(true)
			}
			return s
		}
	}
	// Made outside mu, which every match on the map takes: two that make it at once make the same, and the first is kept.
	if e == nil {
		ready := make([]*triangle, 0, len(w.grid[key])+len(w.bigTri))
		for _, n := range w.grid[key] {
			ready = append(ready, &w.tris[n])
		}
		e = &columnEntry{key: key, tris: append(ready, w.bigTri...)}
	}
	s := stopping{category: category}
	n := 0
	for _, t := range e.tris {
		if t.stops(category) {
			n++
		}
	}
	if n > 0 { // to size: a column is made again whenever the cache let it go
		s.tris, s.keys = make([]*triangle, 0, n), make([]rayKey, 0, n)
	}
	for _, t := range e.tris {
		if t.stops(category) {
			s.tris = append(s.tris, t)
			s.keys = append(s.keys, rayKey{minY: t.minY, maxY: t.maxY, number: t.number})
		}
	}
	s.bucket()
	w.mu.Lock()
	defer w.mu.Unlock()
	if found, ok := w.columns[key]; ok {
		e = found.Value.(*columnEntry)
		if made, ok := e.stop(category); ok {
			return made
		}
	} else {
		if w.order.Len() >= cellCache {
			front := w.order.Front()
			for front.Value.(*columnEntry).used.Swap(false) { // ends: each pass clears one
				w.order.MoveToBack(front)
				front = w.order.Front()
			}
			w.order.Remove(front)
			gone := front.Value.(*columnEntry)
			delete(w.columns, gone.key)
			w.found[foundOf(gone.key)].CompareAndSwap(gone, nil)
		}
		w.columns[key] = w.order.PushBack(e)
	}
	place.Store(e)
	stops := []stopping{s}
	if had := e.stops.Load(); had != nil {
		stops = append(slices.Clone(*had), s)
	}
	e.stops.Store(&stops)
	return s
}

// stop is the column's triangles that stop category, when they are made.
func (e *columnEntry) stop(category int) (stopping, bool) {
	if stops := e.stops.Load(); stops != nil {
		for i := range *stops {
			if s := &(*stops)[i]; s.category == category {
				return *s, true
			}
		}
	}
	return stopping{}, false
}

// Ground is the first surface a ray from (x, top, z) straight down to bottom meets: the highest. ok is false when
// the ray meets none.
func (w *World) Ground(x, z, top, bottom float64, category int) (Ground, bool) {
	ground, ok := w.mapGround(x, z, top, bottom, category)
	if w.overlay == nil {
		return ground, ok
	}
	// An object's top surface is ground too: a ray down the same column; the higher surface wins.
	cast := w.overlay.Ray
	if g, is := w.overlay.(GroundOverlay); is {
		cast = g.GroundRay
	}
	distance, tri, hit := cast([3]float64{x, top, z}, [3]float64{0, -1, 0}, top-bottom, category)
	if !hit {
		return ground, ok
	}
	if n := TriangleNormal(tri, [3]float64{0, -1, 0}); n[1] > probeNormal {
		if y := top - distance; !ok || y > ground.Y {
			g := GroundAt([3]float64{x, y, z}, n, tri.Surface)
			g.Owner, g.Part = tri.Owner, tri.Part
			return g, true
		}
	}
	return ground, ok
}

// mapGround is the map's own ground at a column.
func (w *World) mapGround(x, z, top, bottom float64, category int) (Ground, bool) {
	best := math.Inf(-1)
	var hit *triangle
	s := w.stopping(int(math.Floor(x/cell)), int(math.Floor(z/cell)), category) // each stops the category
	if a, b, ok := s.slabs(bottom, top); ok && b-a <= 1 {
		// Heights within one or two slabs: only those slabs' triangles can pass groundTry's height check (the others lie wholly above
		// or under them, stopping.buckets), read in the column's order as the loop below reads them, each once.
		var one, two []int32
		if a <= b {
			one, two = s.buckets[a], s.buckets[b]
		}
		for p, q := 0, 0; p < len(one) || q < len(two); {
			var n int32
			switch {
			case q == len(two) || p < len(one) && one[p] < two[q]:
				n, p = one[p], p+1
			case p == len(one) || two[q] < one[p]:
				n, q = two[q], q+1
			default: // in both
				n, p, q = one[p], p+1, q+1
			}
			best, hit = groundTry(s.tris[n], x, z, top, bottom, best, hit)
		}
	} else {
		for _, t := range s.tris {
			best, hit = groundTry(t, x, z, top, bottom, best, hit)
		}
	}
	if hit == nil {
		return Ground{}, false
	}
	return newGround(best, hit), true
}

// groundTry is mapGround's test of a triangle: its surface over (x, z) when it is within bottom to top and higher than best.
func groundTry(t *triangle, x, z, top, bottom, best float64, hit *triangle) (float64, *triangle) {
	if float64(t.minX) > x || float64(t.maxX) < x || float64(t.minZ) > z || float64(t.maxZ) < z || float64(t.maxY) < bottom || float64(t.minY) > top {
		return best, hit
	}
	nx, ny, nz, d := t.plane()
	if -probeNormal < ny && ny < probeNormal {
		return best, hit
	}
	y := (d - nx*x - nz*z) / ny
	if y > top || y < bottom || y <= best {
		return best, hit
	}
	if t.insideXZ(x, z) {
		return y, t
	}
	return best, hit
}

// insideXZ reports whether (x, z) lies in the triangle seen from above, either winding.
func (t *triangle) insideXZ(x, z float64) bool {
	e0 := (t.bx-t.ax)*(z-t.az) - (t.bz-t.az)*(x-t.ax)
	e1 := (t.cx-t.bx)*(z-t.bz) - (t.cz-t.bz)*(x-t.bx)
	e2 := (t.ax-t.cx)*(z-t.cz) - (t.az-t.cz)*(x-t.cx)
	return (e0 >= -edgeInside && e1 >= -edgeInside && e2 >= -edgeInside) || (e0 <= edgeInside && e1 <= edgeInside && e2 <= edgeInside)
}

// FlatWorld is an endless floor at that height: the stand-in when a map's collision is not available.
func FlatWorld(height, halfSize float64) *World {
	low, high := -halfSize, halfSize
	return NewWorld([]Triangle9{
		{low, height, low, low, height, high, high, height, high},
		{low, height, low, high, height, high, high, height, low},
	}, nil, nil, "flat", nil)
}

// SoupMesh is a mesh from loose triangles (stand-in worlds): shared corners merged, each edge's wing the third
// corner of the other triangle on it.
func SoupMesh(triangles []Triangle9, masks, surfaces []uint16) *contacts.MeshShape {
	numbers := map[contacts.V3]int32{}
	var vertices []contacts.V3
	corners := make([][3]int32, len(triangles))
	for n, t := range triangles {
		for k := 0; k < 3; k++ {
			p := contacts.V3Of(t[3*k], t[3*k+1], t[3*k+2])
			id, ok := numbers[p]
			if !ok {
				id = int32(len(vertices))
				numbers[p] = id
				vertices = append(vertices, p)
			}
			corners[n][k] = id
		}
	}
	type edgeKey [2]int32
	edges := map[edgeKey][]int{}
	pairs := func(c [3]int32) [3][2]int32 { return [3][2]int32{{c[0], c[1]}, {c[1], c[2]}, {c[2], c[0]}} }
	key := func(u, w int32) edgeKey { return edgeKey{min(u, w), max(u, w)} }
	for n, c := range corners {
		for _, p := range pairs(c) {
			edges[key(p[0], p[1])] = append(edges[key(p[0], p[1])], n)
		}
	}
	records := make([]contacts.MeshRecord, len(corners))
	for n, c := range corners {
		var wings [3]int32
		for k, p := range pairs(c) {
			wings[k] = -1
			for _, other := range edges[key(p[0], p[1])] {
				if other == n {
					continue
				}
				for _, x := range corners[other] {
					if x != p[0] && x != p[1] {
						wings[k] = x
						break
					}
				}
				break
			}
		}
		records[n] = contacts.MeshRecord{A: c[0], B: c[1], C: c[2], W0: wings[0], W1: wings[1], W2: wings[2], Mask: masks[n], Surface: surfaces[n]}
	}
	return contacts.NewMeshShape(vertices, records, 0xFFFF, nil, contacts.V3{1, 1, 1})
}
