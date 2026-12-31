// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package collision

import (
	"math"
	"sync"
)

// rayEpsilon is the ray walk's tolerance (combat's EPSILON).
const rayEpsilon = 1e-9

// TriInfo is a collision triangle as the ray queries hand it back.
type TriInfo struct {
	A, B, C [3]float64
	Number  int
	Mask    int
	Surface int
	// Owner is the entity of the map object a face belongs to when a hero standing on it is carried by it (0: none).
	Owner uint32
	// Part is the model node of the shape a face belongs to (the parent frame's sub-index).
	Part int
	// Object is the entity of the map object a face belongs to, carrying or not (0: the map's own face).
	Object uint32
}

func (t *triangle) info() TriInfo {
	return TriInfo{
		A: [3]float64{t.ax, t.ay, t.az}, B: [3]float64{t.bx, t.by, t.bz}, C: [3]float64{t.cx, t.cy, t.cz},
		Number: int(t.number), Mask: int(t.mask), Surface: int(t.surface),
	}
}

// TriangleNormal is the unit normal of a collision triangle, on the side a ray along direction came from.
func TriangleNormal(t TriInfo, direction [3]float64) [3]float64 {
	e1 := [3]float64{t.B[0] - t.A[0], t.B[1] - t.A[1], t.B[2] - t.A[2]}
	e2 := [3]float64{t.C[0] - t.A[0], t.C[1] - t.A[1], t.C[2] - t.A[2]}
	nx := float64(e1[1]*e2[2]) - float64(e1[2]*e2[1])
	ny := float64(e1[2]*e2[0]) - float64(e1[0]*e2[2])
	nz := float64(e1[0]*e2[1]) - float64(e1[1]*e2[0])
	size := math.Sqrt(nx*nx + ny*ny + nz*nz)
	if size == 0 {
		size = 1
	}
	nx, ny, nz = nx/size, ny/size, nz/size
	if nx*direction[0]+ny*direction[1]+nz*direction[2] > 0 {
		nx, ny, nz = -nx, -ny, -nz
	}
	return [3]float64{nx, ny, nz}
}

// RayHit is the distance along a ray to the first triangle of the map's collision within length (the grid columns
// the ray crosses, nearest first), with that triangle; ok is false when nothing is in the way. ignore leaves out
// triangles the ray should pass (nil: none).
func (w *World) RayHit(origin, direction [3]float64, length float64, category int, ignore func(TriInfo) bool) (float64, TriInfo, bool) {
	distance, tri, ok := w.mapRayHit(origin, direction, length, category, ignore)
	if w == nil || w.overlay == nil {
		return distance, tri, ok
	}
	if d, t, hit := w.overlay.Ray(origin, direction, length, category); hit && (!ok || d < distance) && (ignore == nil || !ignore(t)) {
		return d, t, true
	}
	return distance, tri, ok
}

// NearBox says whether a face that stops the category may stand in the box: when it does not, every ray that stays in the box misses
// (RayHit). It costs about as much as one short ray, for a caller about to cast many from one spot.
func (w *World) NearBox(low, high [3]float64, category int) bool {
	if w == nil {
		return false
	}
	return w.OverlayNearBox(low, high, category) || w.MapNearBox(low, high, category)
}

// OverlayNearBox is NearBox's part for the overlay alone: an overlay that cannot say is near.
func (w *World) OverlayNearBox(low, high [3]float64, category int) bool {
	if w == nil || w.overlay == nil {
		return false
	}
	o, ok := w.overlay.(BoxOverlay)
	return !ok || o.NearBox(low, high, category)
}

// MapNearBox is NearBox's part for the map alone, which reads only the map's triangles: nothing changes them after NewWorld.
func (w *World) MapNearBox(low, high [3]float64, category int) bool {
	if w == nil {
		return false
	}
	// Whether any face is in the box: the order of the checks cannot change the answer, so a column's buckets of the box's heights
	// (stopping.slabs) stand for its triangles; the big triangles are in every column's, and again below for a box over none.
	for i := int(math.Floor(low[0] / cell)); i <= int(math.Floor(high[0]/cell)); i++ {
		for j := int(math.Floor(low[2] / cell)); j <= int(math.Floor(high[2]/cell)); j++ {
			s := w.stopping(i, j, category)
			if a, b, ok := s.slabs(low[1], high[1]); ok {
				for at := a; at <= b; at++ {
					for _, n := range s.buckets[at] {
						if s.tris[n].inBox(low, high, category) {
							return true
						}
					}
				}
				continue
			}
			for _, t := range s.tris {
				if t.inBox(low, high, category) {
					return true
				}
			}
		}
	}
	for _, t := range w.bigTri {
		if t.inBox(low, high, category) {
			return true
		}
	}
	return false
}

// inBox says whether the triangle stops the category and its bounds meet the box.
func (t *triangle) inBox(low, high [3]float64, category int) bool {
	return int(t.mask)&category != 0 &&
		float64(t.maxX) >= low[0] && float64(t.minX) <= high[0] &&
		float64(t.maxY) >= low[1] && float64(t.minY) <= high[1] &&
		float64(t.maxZ) >= low[2] && float64(t.minZ) <= high[2]
}

// MapRayMeets says whether RayHit with no ignore meets a triangle of the map alone, which it reads only: nothing changes them after
// NewWorld.
func (w *World) MapRayMeets(origin, direction [3]float64, length float64, category int) bool {
	_, _, ok := w.mapRayHit(origin, direction, length, category, nil)
	return ok
}

// OverlayRay is RayHit's part for the overlay alone (false with none): with no ignore, RayHit answers it when it meets a face
// nearer than the map's, else the map's.
func (w *World) OverlayRay(origin, direction [3]float64, length float64, category int) (float64, TriInfo, bool) {
	if w == nil || w.overlay == nil {
		return 0, TriInfo{}, false
	}
	return w.overlay.Ray(origin, direction, length, category)
}

// OverlayRayMeets says whether RayHit with no ignore meets a face of the overlay: RayHit meets something when MapRayMeets or this
// says so.
func (w *World) OverlayRayMeets(origin, direction [3]float64, length float64, category int) bool {
	if w == nil || w.overlay == nil {
		return false
	}
	_, _, hit := w.overlay.Ray(origin, direction, length, category)
	return hit
}

// mapRayHit is RayHit against the map alone.
func (w *World) mapRayHit(origin, direction [3]float64, length float64, category int, ignore func(TriInfo) bool) (float64, TriInfo, bool) {
	distance, t := w.mapRay(origin, direction, length, math.Inf(-1), category, ignore)
	if t == nil {
		return 0, TriInfo{}, false
	}
	return distance, t.info(), true
}

// A Wall is the triangle of a map that last stopped a ray (World.Blocked).
type Wall struct {
	of *worldData
	t  *triangle
}

// Blocked reports whether the map alone stops the ray nearer than limit, as mapRayHit's nearest triangle says. Any triangle that
// near answers it, so the one last found is tried first and the walk ends at the first one: from one tick to the next it is
// nearly always the same wall between two bodies. last is one category's; one of another map is not tried.
func (w *World) Blocked(origin, direction [3]float64, limit float64, category int, last *Wall) bool {
	if w == nil {
		return false
	}
	if w.StoppedBy(origin, direction, limit, last) {
		return true
	}
	distance, t := w.mapRay(origin, direction, limit, limit, category, nil)
	if t == nil || distance >= limit {
		return false
	}
	last.of, last.t = w.worldData, t
	return true
}

// StoppedBy reports whether the wall, one that stopped another ray, stops this one nearer than limit.
func (w *World) StoppedBy(origin, direction [3]float64, limit float64, wall *Wall) bool {
	if wall.of != w.worldData || wall.t == nil {
		return false
	}
	hit, ok := rayTriangle(origin[0], origin[1], origin[2], direction[0], direction[1], direction[2], wall.t)
	return ok && hit < limit
}

// mapRay is the map's nearest triangle on the ray within length and its distance (nil: none), or the first one found nearer than
// enough.
func (w *World) mapRay(origin, direction [3]float64, length, enough float64, category int, ignore func(TriInfo) bool) (float64, *triangle) {
	if w == nil || length <= 0 {
		return 0, nil
	}
	walk := newColumnWalk(origin, direction)
	seen := seenSets.Get().(*seenSet)
	defer seenSets.Put(seen)
	defer seen.reset()
	q := rayQuery{
		ox: origin[0], oy: origin[1], oz: origin[2], dx: direction[0], dy: direction[1], dz: direction[2],
		ignore: ignore, seen: seen, best: math.Inf(1),
	}
	start := 0.0
	for start <= length {
		end := math.Min(math.Min(walk.nextX, walk.nextZ), length)
		low, high := q.oy+q.dy*start, q.oy+q.dy*end
		low, high = math.Min(low, high)-rayEpsilon, math.Max(low, high)+rayEpsilon
		column := w.stopping(walk.i, walk.j, category)
		q.scan(&column, low, high)
		if q.best <= end || q.best < enough {
			if q.best <= length {
				return q.best, q.bestTriangle
			}
			return 0, nil
		}
		start = walk.advance()
		if start == math.Inf(1) {
			break
		}
	}
	if q.best <= length {
		return q.best, q.bestTriangle
	}
	return 0, nil
}

// columnWalk is a ray's walk over the grid columns (a 2D DDA on x and z): the column it is in, the way it steps and
// how far along the ray the next column edge in x and in z is.
type columnWalk struct {
	i, j                         int
	stepI, stepJ                 int
	nextX, nextZ, deltaX, deltaZ float64
}

func newColumnWalk(origin, direction [3]float64) columnWalk {
	ox, oz := origin[0], origin[2]
	dx, dz := direction[0], direction[2]
	c := columnWalk{i: int(math.Floor(ox / cell)), j: int(math.Floor(oz / cell)), stepI: -1, stepJ: -1}
	if dx > 0 {
		c.stepI = 1
	}
	if dz > 0 {
		c.stepJ = 1
	}
	big := math.Inf(1)
	c.nextX, c.nextZ, c.deltaX, c.deltaZ = big, big, big, big
	if math.Abs(dx) > rayEpsilon {
		edge := c.i
		if c.stepI > 0 {
			edge++
		}
		c.nextX = (float64(edge)*cell - ox) / dx
		c.deltaX = cell / math.Abs(dx)
	}
	if math.Abs(dz) > rayEpsilon {
		edge := c.j
		if c.stepJ > 0 {
			edge++
		}
		c.nextZ = (float64(edge)*cell - oz) / dz
		c.deltaZ = cell / math.Abs(dz)
	}
	return c
}

// advance steps into the next column and returns how far along the ray it begins.
func (c *columnWalk) advance() float64 {
	if c.nextX < c.nextZ {
		start := c.nextX
		c.nextX, c.i = c.nextX+c.deltaX, c.i+c.stepI
		return start
	}
	start := c.nextZ
	c.nextZ, c.j = c.nextZ+c.deltaZ, c.j+c.stepJ
	return start
}

// rayQuery is a ray's search for the nearest triangle: the triangles already tested and the best hit so far.
type rayQuery struct {
	ox, oy, oz, dx, dy, dz float64
	ignore                 func(TriInfo) bool
	seen                   *seenSet
	best                   float64
	bestTriangle           *triangle
}

// scan tests the column's triangles that stop the category (World.stopping) and reach the heights low to high, in the column's
// order; the checks read the triangles' keys (rayKey). Heights within one slab read that slab's bucket alone: the triangles it
// leaves out fail the height check, and the bucket keeps the column's order.
func (q *rayQuery) scan(column *stopping, low, high float64) {
	if a, okA := slabOf(low); okA && column.buckets != nil {
		if b, okB := slabOf(high); okB && a == b {
			if a -= column.first; a >= 0 && a < len(column.buckets) {
				for _, n := range column.buckets[a] {
					q.try(column, int(n), low, high)
				}
			}
			return
		}
	}
	for n := range column.keys {
		q.try(column, n, low, high)
	}
}

// try tests the column's triangle n if it reaches the heights low to high and the ray has not tested it yet.
func (q *rayQuery) try(column *stopping, n int, low, high float64) {
	k := &column.keys[n]
	if float64(k.maxY) < low || float64(k.minY) > high || !q.seen.add(k.number) {
		return
	}
	t := column.tris[n]
	if q.ignore != nil && q.ignore(t.info()) {
		return
	}
	if hit, ok := rayTriangle(q.ox, q.oy, q.oz, q.dx, q.dy, q.dz, t); ok && hit < q.best {
		q.best, q.bestTriangle = hit, t
	}
}

// seenSet is the triangles a ray has tested (a bit per triangle number, and the numbers set, to clear them after).
type seenSet struct {
	bits []uint64
	set  []int32
}

// seenSets are the rays' sets, kept for the next ray.
var seenSets = sync.Pool{New: func() any { return &seenSet{} }}

// add marks the triangle and says whether it was not marked yet.
func (s *seenSet) add(number int32) bool {
	word, bit := int(number)>>6, uint64(1)<<(uint(number)&63)
	if word >= len(s.bits) {
		s.bits = append(s.bits, make([]uint64, word+1-len(s.bits))...)
	}
	if s.bits[word]&bit != 0 {
		return false
	}
	s.bits[word] |= bit
	s.set = append(s.set, number)
	return true
}

// reset clears the marks.
func (s *seenSet) reset() {
	for _, n := range s.set {
		s.bits[int(n)>>6] = 0
	}
	s.set = s.set[:0]
}

// rayTriangle is Moeller-Trumbore, both sides.
func rayTriangle(ox, oy, oz, dx, dy, dz float64, t *triangle) (float64, bool) {
	ax, ay, az := t.ax, t.ay, t.az
	e1x, e1y, e1z := t.bx-ax, t.by-ay, t.bz-az
	e2x, e2y, e2z := t.cx-ax, t.cy-ay, t.cz-az
	px, py, pz := dy*e2z-dz*e2y, dz*e2x-dx*e2z, dx*e2y-dy*e2x
	det := e1x*px + e1y*py + e1z*pz
	if -1e-12 < det && det < 1e-12 {
		return 0, false
	}
	inv := 1.0 / det
	sx, sy, sz := ox-ax, oy-ay, oz-az
	u := (sx*px + sy*py + sz*pz) * inv
	if u < 0 || u > 1 {
		return 0, false
	}
	qx, qy, qz := sy*e1z-sz*e1y, sz*e1x-sx*e1z, sx*e1y-sy*e1x
	v := (dx*qx + dy*qy + dz*qz) * inv
	if v < 0 || u+v > 1 {
		return 0, false
	}
	hit := (e2x*qx + e2y*qy + e2z*qz) * inv
	return hit, hit > 1e-6
}
