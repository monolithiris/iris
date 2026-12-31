// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package contacts

import (
	"math"
	"slices"
	"sync"
)

// The probe's sweep through the world.

const (
	sweepBox   float32 = 0.0199999996 // the mesh sweep's box margin (xmmword_7FF78B585E40)
	sweepReach float64 = 0.05         // m: the candidates' box over the points' reach (any margin over the 1.25 cm target)
)

// quaternionProduct is a b, lane for lane as the mesh sweep turns its points:
// ((b.x (a.w, a.z, -a.y, -a.x) + b.w a) + b.y (-a.z, a.w, a.x, -a.y)) + b.z (a.y, -a.x, a.w, -a.z).
func quaternionProduct(a, b Quat) Quat {
	ax, ay, az, aw := a[0], a[1], a[2], a[3]
	bx, by, bz, bw := b[0], b[1], b[2], b[3]
	first := Quat{float32(aw * bx), float32(az * bx), float32(-ay * bx), float32(-ax * bx)}
	own := Quat{float32(bw * ax), float32(bw * ay), float32(bw * az), float32(bw * aw)}
	second := Quat{float32(-az * by), float32(aw * by), float32(ax * by), float32(-ay * by)}
	third := Quat{float32(ay * bz), float32(-ax * bz), float32(aw * bz), float32(-az * bz)}
	var out Quat
	for k := 0; k < 4; k++ {
		out[k] = float32(float32(first[k]+own[k])+second[k]) + third[k]
	}
	return out
}

func mul(a, b V3) V3 {
	return V3{float32(a[0] * b[0]), float32(a[1] * b[1]), float32(a[2] * b[2])}
}

// SweepHit is where a sweep stopped: the fraction of the move, the contact point and normal, the shape and, for a
// mesh, the triangle (-1 for the other shapes).
type SweepHit struct {
	Fraction float32
	Point    V3
	Normal   V3
	Shape    *StaticShape
	Triangle int
}

// queryBuffers are the triangle lists of the sweeps' mesh queries, kept for the next sweep.
var queryBuffers = sync.Pool{New: func() any { return new([]int) }}

// shapeBuffers are the shape lists of the scene sweeps' broadphase queries.
var shapeBuffers = sync.Pool{New: func() any { return new([]*StaticShape) }}

// meshSweep is a convex sweep against a mesh: points (radius radius, no rotation) at start moved
// to end. In the mesh's frame (turned back by its rotation, times the inverse scale) the points are recentred on
// their box; each triangle the swept box meets is cast (: the GJK ray cast, the triangle's radius
// 0.01, no shrink) with the best fraction so far as its limit, so of equal hits the first stays (unverified: the
// BVH's order is not kept, it matters only for equal fractions). The point comes back times the scale, turned and
// moved, the normal turned.
func meshSweep(s *StaticShape, start, end V3, points []V3, radius float32, category int, tMax float32, opts CastOptions,
	around *Around) (SweepHit, bool) {
	return meshSweepPruned(s, start, end, points, radius, category, tMax, opts, true, around)
}

// meshSweepPruned is meshSweep, with prune false casting every triangle in the swept box (the reference of the pruned sweep). It
// takes them from around where that holds them (nil: from the mesh).
func meshSweepPruned(s *StaticShape, start, end V3, points []V3, radius float32, category int, tMax float32, opts CastOptions,
	prune bool, around *Around) (SweepHit, bool) {
	mesh := s.Geometry.(*MeshShape)
	t, q := V3{}, Identity
	if s.Frame != nil {
		t, q = s.Frame.T, s.Frame.Q
	}
	inverse := mesh.InverseScale
	localStart := mul(unrotate(q, sub(start, t)), inverse)
	localEnd := mul(unrotate(q, sub(end, t)), inverse)
	r := float32(radius * inverse[0])
	conjugate := Quat{-q[0], -q[1], -q[2], q[3]}
	turn := Frame{C: columns(quaternionProduct(conjugate, Identity)), T: rotate(conjugate, sub(start, t))}
	var movedOwn [16]V3 // the ground probe's disc too (mover.discPoints)
	moved := movedOwn[:0]
	for _, p := range points {
		moved = append(moved, mul(transform(p, turn), inverse))
	}
	low, high := moved[0], moved[0]
	for _, p := range moved[1:] {
		low = V3{minps(low[0], p[0]), minps(low[1], p[1]), minps(low[2], p[2])}
		high = V3{maxps(high[0], p[0]), maxps(high[1], p[1]), maxps(high[2], p[2])}
	}
	centre := scale(add(high, low), 0.5)
	localEnd = add(localEnd, sub(centre, localStart))
	for i, p := range moved {
		moved[i] = sub(p, centre)
	}
	translation := sub(localEnd, centre)
	half := add(add(scale(sub(high, low), 0.5), V3{r, r, r}), V3{sweepBox, sweepBox, sweepBox})
	var boxLow, boxHigh [3]float64
	for k := 0; k < 3; k++ {
		boxLow[k] = float64(minps(centre[k], localEnd[k])) - float64(half[k])
		boxHigh[k] = float64(maxps(centre[k], localEnd[k])) + float64(half[k])
	}
	if mesh.Scale != (V3{1, 1, 1}) { // the query runs on the scaled corners
		for k := 0; k < 3; k++ { // the products round to float32 (the unrounded box times the scale)
			endLow, endHigh := float32(boxLow[k]*float64(mesh.Scale[k])), float32(boxHigh[k]*float64(mesh.Scale[k]))
			boxLow[k] = math.Min(float64(endLow), float64(endHigh)) - float64(sweepBox)
			boxHigh[k] = math.Max(float64(endLow), float64(endHigh)) + float64(sweepBox)
		}
	}
	frameB := Matrix(centre, Identity)
	radiusB := maxps(skin, r)
	var best CastResult
	bestNumber := -1
	numbers := queryBuffers.Get().(*[]int)
	defer queryBuffers.Put(numbers)
	var near *sweptCapsule
	if prune {
		capsule := newSweptCapsule(centre, translation, moved, radiusB)
		near = &capsule
	}
	if held, ok := around.of(s, boxLow, boxHigh); ok {
		*numbers = mesh.queryAmong((*numbers)[:0], held, boxLow, boxHigh, near)
	} else {
		*numbers = mesh.queryNear((*numbers)[:0], boxLow, boxHigh, category, near, false)
	}
	*numbers = mesh.walkOrder(*numbers, translation)
	for _, number := range *numbers {
		corners := mesh.RawCorners(number)
		hit, ok := ShapeCast(corners, skin, moved, radiusB, translation, tMax, opts, nil, &frameB, true)
		if ok {
			tMax = hit.Fraction
			best, bestNumber = hit, number
		}
	}
	if bestNumber < 0 {
		return SweepHit{}, false
	}
	return SweepHit{
		Fraction: best.Fraction, Point: add(rotate(q, mul(best.Point, mesh.Scale)), t), Normal: rotate(q, best.Normal),
		Shape: s, Triangle: bestNumber,
	}, true
}

// sweptCapsule bounds everything a sweep's points pass: the segment their centre moves along, and how far from it they
// reach (the points' farthest, the radius, the cast's target distance and a margin far over float32 rounding).
type sweptCapsule struct {
	from, along [3]float64
	lengthSq    float64
	reach       float64
}

// sweptMargin is the room left over the cast's own target distance (castTolerance) when a triangle is passed over.
const sweptMargin = 0.05

func newSweptCapsule(centre, translation V3, moved []V3, radius float32) sweptCapsule {
	c := sweptCapsule{from: to64(centre), along: to64(translation)}
	c.lengthSq = c.along[0]*c.along[0] + c.along[1]*c.along[1] + c.along[2]*c.along[2]
	var widest float64
	for _, p := range moved {
		widest = math.Max(widest, math.Sqrt(float64(p[0])*float64(p[0])+float64(p[1])*float64(p[1])+float64(p[2])*float64(p[2])))
	}
	c.reach = widest + float64(radius) + float64(skin) + float64(castTolerance) + sweptMargin
	return c
}

// mayMeet says a triangle (its corners in the sweep's frame) may come within the cast's target distance of the moving
// points: its bounding sphere comes within the reach of the segment. One that may not cannot be hit (ShapeCast stops only
// within the target distance), so leaving it out changes no sweep's result; this only spares the GJK of the triangles that
// are in the sweep's box but away from its path (a long sweep across the map's box).
func (c sweptCapsule) mayMeet(corners []V3) bool {
	var centre [3]float64
	for _, p := range corners {
		for k := 0; k < 3; k++ {
			centre[k] += float64(p[k]) / float64(len(corners))
		}
	}
	var radiusSq float64
	for _, p := range corners {
		d := [3]float64{float64(p[0]) - centre[0], float64(p[1]) - centre[1], float64(p[2]) - centre[2]}
		radiusSq = math.Max(radiusSq, d[0]*d[0]+d[1]*d[1]+d[2]*d[2])
	}
	return c.mayMeetSphere(centre, math.Sqrt(radiusSq))
}

// mayMeetSphere says a sphere comes within the reach of the segment (a NaN is taken to).
func (c sweptCapsule) mayMeetSphere(centre [3]float64, radius float64) bool {
	rel := [3]float64{centre[0] - c.from[0], centre[1] - c.from[1], centre[2] - c.from[2]}
	t := 0.0
	if c.lengthSq > 0 {
		t = math.Max(0, math.Min(1, (rel[0]*c.along[0]+rel[1]*c.along[1]+rel[2]*c.along[2])/c.lengthSq))
	}
	d := [3]float64{rel[0] - t*c.along[0], rel[1] - t*c.along[1], rel[2] - t*c.along[2]}
	limit := radius + c.reach
	return !(d[0]*d[0]+d[1]*d[1]+d[2]*d[2] > limit*limit)
}

// SceneSweep is the probe's convex sweep through the world (
// ): points (radius radius) in a frame at start with no rotation, moved to end, against each shape
// the swept box meets whose mask has the category: meshes by meshSweep, polytopes, capsules and spheres by the GJK
// ray cast in their frames. The broadphase hands the
// best fraction on as the next shape's limit, so a later shape counts only when it is strictly closer
// (unverified: proxy order for the tree's, which matters only for equal fractions).
func SceneSweep(w *StaticWorld, start, end V3, points []V3, radius float32, category int) (SweepHit, bool) {
	return SceneSweepOver(w, nil, start, end, points, radius, category)
}

// SceneSweepOver is SceneSweep with more shapes in the world: the other characters' bodies (a body's SetObstacles), after the map's.
func SceneSweepOver(w *StaticWorld, extra []*StaticShape, start, end V3, points []V3, radius float32, category int) (SweepHit, bool) {
	return sceneSweep(w, nil, extra, start, end, points, radius, category, CastOptions{})
}

// SceneSweepAround is SceneSweepOver with the map's shapes and triangles from around, which it fills anew where the sweep leaves
// its box: for one body's sweeps, each near the last.
func SceneSweepAround(w *StaticWorld, around *Around, extra []*StaticShape, start, end V3, points []V3, radius float32, category int) (SweepHit, bool) {
	return sceneSweep(w, around, extra, start, end, points, radius, category, CastOptions{})
}

// aroundGrow is how far in metres past a sweep's box an Around reaches: a few ticks of a fall, with few triangles in it.
const aroundGrow = 1.0

// Around is what of a map a box round a sweep holds: the shapes whose fat boxes meet it and, of each mesh that stands in the
// world's own frame and scale, the triangles whose bounds do. A map never changes once made (StaticWorld), so it holds until a
// sweep leaves the box or asks another map or category.
type Around struct {
	world     *StaticWorld
	category  int
	low, high [3]float64
	shapes    []*StaticShape
	numbers   [][]int // by shape: the triangles of such a mesh, empty for any other shape
}

// holds says whether the box is inside.
func (a *Around) holds(low, high [3]float64) bool {
	return a.low[0] <= low[0] && a.low[1] <= low[1] && a.low[2] <= low[2] && high[0] <= a.high[0] && high[1] <= a.high[1] && high[2] <= a.high[2]
}

// fill takes what the box low to high and aroundGrow round it meets.
func (a *Around) fill(w *StaticWorld, low, high [3]float64, category int) {
	a.world, a.category = w, category
	for k := range low {
		a.low[k], a.high[k] = low[k]-aroundGrow, high[k]+aroundGrow
	}
	a.shapes = w.QueryAppend(a.shapes[:0], a.low, a.high)
	for len(a.numbers) < len(a.shapes) {
		a.numbers = append(a.numbers, nil)
	}
	for i, s := range a.shapes {
		a.numbers[i] = a.numbers[i][:0]
		if mesh, ok := s.Geometry.(*MeshShape); ok && s.ownFrame() {
			a.numbers[i] = mesh.queryNear(a.numbers[i], a.low, a.high, category, nil, true)
		}
	}
}

// ownFrame says whether the mesh stands in the world's own frame and scale.
func (s *StaticShape) ownFrame() bool {
	return s.Frame == nil && s.Geometry.(*MeshShape).Scale == V3{1, 1, 1}
}

// of is the triangles of the mesh s that a query of the box can give, false where it must ask the mesh.
func (a *Around) of(s *StaticShape, low, high [3]float64) ([]int, bool) {
	if a == nil || !s.ownFrame() || !a.holds(low, high) {
		return nil, false
	}
	i := slices.Index(a.shapes, s)
	if i < 0 {
		return nil, false
	}
	return a.numbers[i], true
}

// append is w.QueryAppend of the box, from what is held.
func (a *Around) append(out []*StaticShape, w *StaticWorld, low, high [3]float64, category int) []*StaticShape {
	if a.world != w || a.category != category || !a.holds(low, high) {
		a.fill(w, low, high, category)
	}
	for _, s := range a.shapes {
		if overlaps(low, high, to64(s.FatLow), to64(s.FatHigh)) {
			out = append(out, s)
		}
	}
	return out
}

// SceneSweepTouching is SceneSweep that also takes a shape it touches where it starts, as a hit at fraction 0 (HitTouching). With
// start and end the same it asks what the points overlap.
func SceneSweepTouching(w *StaticWorld, start, end V3, points []V3, radius float32, category int) (SweepHit, bool) {
	return sceneSweep(w, nil, nil, start, end, points, radius, category, CastOptions{HitTouching: true})
}

// SceneSweepWith is SceneSweepOver with the cast's options (a query that takes a shape it starts in contact with, HitTouching).
func SceneSweepWith(w *StaticWorld, extra []*StaticShape, start, end V3, points []V3, radius float32, category int, opts CastOptions) (SweepHit, bool) {
	return sceneSweep(w, nil, extra, start, end, points, radius, category, opts)
}

func sceneSweep(w *StaticWorld, around *Around, extra []*StaticShape, start, end V3, points []V3, radius float32, category int, opts CastOptions) (SweepHit, bool) {
	translation := sub(end, start)
	var widest float64
	for _, p := range points {
		widest = math.Max(widest, math.Max(math.Abs(float64(p[0])), math.Max(math.Abs(float64(p[1])), math.Abs(float64(p[2])))))
	}
	reach := widest + float64(radius) + sweepReach
	var low, high [3]float64
	for k := 0; k < 3; k++ {
		low[k] = math.Min(float64(start[k]), float64(end[k])) - reach
		high[k] = math.Max(float64(start[k]), float64(end[k])) + reach
	}
	frameB := Matrix(start, Identity)
	radiusB := maxps(skin, radius)
	var best SweepHit
	found := false
	tMax := float32(1.0)
	buffer := shapeBuffers.Get().(*[]*StaticShape)
	defer shapeBuffers.Put(buffer)
	var shapes []*StaticShape
	if around != nil {
		shapes = around.append((*buffer)[:0], w, low, high, category)
	} else if w != nil {
		shapes = w.QueryAppend((*buffer)[:0], low, high)
	} else {
		shapes = (*buffer)[:0]
	}
	defer func() { clear(shapes); *buffer = shapes[:0] }()
	for _, s := range extra {
		if overlaps(low, high, to64(s.FatLow), to64(s.FatHigh)) {
			shapes = append(shapes, s)
		}
	}
	for _, s := range shapes {
		if s.Mask&category == 0 {
			continue
		}
		if s.Kind == KindMesh {
			if hit, ok := meshSweep(s, start, end, points, radius, category, tMax, opts, around); ok {
				tMax = hit.Fraction
				best, found = hit, true
			}
			continue
		}
		var corners []V3
		var own float32
		switch g := s.Geometry.(type) {
		case *Hull:
			corners, own = g.Vertices, skin
		case *Capsule:
			corners, own = []V3{g.A, g.B}, g.Radius
		case *Sphere:
			corners, own = []V3{g.Centre}, g.Radius
		}
		var frameA *Frame
		if s.Frame != nil {
			m := s.matrix
			frameA = &m
		}
		if hit, ok := ShapeCast(corners, own, points, radiusB, translation, tMax, opts, frameA, &frameB, true); ok {
			tMax = hit.Fraction
			best, found = SweepHit{Fraction: hit.Fraction, Point: hit.Point, Normal: hit.Normal, Shape: s, Triangle: -1}, true
		}
	}
	return best, found
}

// guardedInverse is 1/total refined from rcpps, 0 when |total| is not over TINY.
func guardedInverse(total float32) float32 {
	if !(float64(maxps(zeroMinus(total), total)) > tiny) {
		return 0
	}
	r := recipEstimate(total)
	return float32(float32(2.0-float32(r*total)) * r)
}

// ClosestOnTriangle is the triangle's point nearest p: the corner, edge or face region of p by
// the barycentric tests, each division by a refined rcpps.
func ClosestOnTriangle(a, b, c, p V3) V3 {
	pa, pb, pc := sub(a, p), sub(b, p), sub(c, p)
	ab, ac, cb := sub(pb, pa), sub(pc, pa), sub(pc, pb)
	d1, d2 := -dot(ab, pa), -dot(ac, pa)
	abB, acC := dot(ab, pb), dot(ac, pc)
	cbB, cbC := -dot(cb, pb), dot(cb, pc)
	n := cross(ab, ac)
	va := dot(cross(pb, pc), n)
	vb := dot(cross(pc, pa), n)
	vc := dot(cross(pa, pb), n)
	if d1 <= 0 && d2 <= 0 {
		return a
	}
	if abB <= 0 && cbB <= 0 {
		return b
	}
	if acC <= 0 && cbC <= 0 {
		return c
	}
	if abB > 0 && d1 > 0 && vc <= 0 {
		inverse := guardedInverse(d1 + abB)
		return add(scale(b, float32(inverse*d1)), scale(a, float32(inverse*abB)))
	}
	if acC > 0 && d2 > 0 && vb <= 0 {
		inverse := guardedInverse(d2 + acC)
		return add(scale(c, float32(inverse*d2)), scale(a, float32(inverse*acC)))
	}
	if cbC > 0 && cbB > 0 && va <= 0 {
		inverse := guardedInverse(cbB + cbC)
		return add(scale(c, float32(inverse*cbB)), scale(b, float32(inverse*cbC)))
	}
	inverse := guardedInverse(float32(vb+va) + vc)
	return add(add(scale(b, float32(inverse*vb)), scale(a, float32(inverse*va))), scale(c, float32(inverse*vc)))
}
