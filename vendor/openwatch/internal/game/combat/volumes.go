// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"math"

	"openwatch/internal/game/bots"
	"openwatch/internal/game/props"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/stu/stuname"
	"openwatch/internal/vec"
)

// Volume is one hit volume of a body in the body's own frame (metres, y up, z the facing): a capsule around the
// segment A-B, a sphere when A and B are the same, and whether a hit in it counts as a head hit.
type Volume struct {
	A, B   Vec
	Radius float64
	Head   bool
	// Crit is the multiplier of the crit info the body's definition pairs with the volume's region (CritTable); 0 for a volume
	// that is not a head (Head false).
	Crit float64
	// Region is the volume's part label (STUCollisionPartLabel, the holder's m_partLabel); 0 for none.
	Region uint64
	// Vertices, Planes (normal, offset: n.p <= d inside) and Triangles (indexes into Vertices): a convex hull with Planes, a
	// triangle mesh with Triangles; for both A, B and Radius do not count.
	Vertices  []Vec
	Planes    [][4]float64
	Triangles [][3]int32
}

// CritTable is, by part label, the multiplier of a definition's crit regions: its health component's m_critRegions
// ({m_partLabel, m_critInfo}) with each crit info's m_damageMult (STUCritInfo, 03B). DATA: the heroes and most units name one
// region, 0x0DA000000000000D with 0x05C0000000000015 (2); the definition 0x1EBB names that one and 0x0DA0000000000015 with
// 0x05C0000000000039 (4). The client's reader of the pair is not traced (STUCritRegion and STUCritInfo have no code of their
// own in the index; field-uses finds no access to m_critRegions or m_damageMult).
type CritTable map[uint64]float64

// CritTableOf is the crit table of an entity definition (a body's or an entity's) in the graph data; nil for a definition the
// data lacks or one with no crit region. A region whose crit info the data lacks is left out.
func CritTableOf(store *graph.Store, definition uint64) CritTable {
	if store == nil {
		return nil
	}
	d, ok := store.Definition(definition)
	if !ok {
		return nil
	}
	var table CritTable
	for _, r := range data.Lst(d.ComponentField(healthComponent, critRegionsField)) {
		region := data.Obj(r)
		info, ok := store.Record(data.GUID(region[stuname.M_critInfo]))
		label := data.GUID(region[partLabelField])
		if !ok || label == 0 {
			continue
		}
		if table == nil {
			table = CritTable{}
		}
		table[label] = data.Float(info.Fields[damageMultField])
	}
	return table
}

// The health component, its crit regions (+0x8, STUCritRegion[]: m_partLabel, m_critInfo) and a crit info's multiplier
// (STUCritInfo +0x18).
const (
	healthComponent  = "STUHealthComponent"
	critRegionsField = "m_critRegions"
	partLabelField   = "m_partLabel"
	damageMultField  = "m_damageMult"
)

// VolumesOf are a model's hit volumes (props.PoseHitVolumes, in the model's frame) as a body's: a head every one whose region the
// body's crit table names, with that region's multiplier. After commit 3f81ba07, where a hand-copied
// table of the training bot's volumes in its two poses stood. Before the crit infos were read, the head was the one volume of
// the identifier table's combat.critical_region and its multiplier 2 for every body.
func VolumesOf(model []props.HitVolume, crits CritTable) []Volume {
	out := make([]Volume, 0, len(model))
	for _, v := range model {
		crit, head := crits[v.Region]
		volume := Volume{
			A:      Vec{float64(v.A[0]), float64(v.A[1]), float64(v.A[2])},
			B:      Vec{float64(v.B[0]), float64(v.B[1]), float64(v.B[2])},
			Radius: float64(v.Radius), Head: head && v.Region != 0, Crit: crit, Region: v.Region,
			Triangles: v.Triangles,
		}
		if len(v.Vertices) > 0 {
			volume.Vertices = make([]Vec, 0, len(v.Vertices))
		}
		if len(v.Planes) > 0 {
			volume.Planes = make([][4]float64, 0, len(v.Planes))
		}
		for _, c := range v.Vertices {
			volume.Vertices = append(volume.Vertices, Vec{float64(c[0]), float64(c[1]), float64(c[2])})
		}
		for _, p := range v.Planes {
			volume.Planes = append(volume.Planes, [4]float64{float64(p[0]), float64(p[1]), float64(p[2]), float64(p[3])})
		}
		out = append(out, volume)
	}
	return out
}

// SurfaceNormal is the way out of the body at a point on it, in the world: away from the axis of the capsule nearest the point, a hull's outermost plane. A
// hull of a made entity or a mesh volume, whose faces are not to hand, is away from its middle. INFERRED: the client's hit record (+0x10) comes out of its
// physics cast against the same shapes; that it is the shape's surface normal there is not read, its use by the wall bounce is.
func (t Target) SurfaceNormal(at Vec) Vec {
	away := func(from Vec) Vec {
		d := vec.Sub(at, from)
		if vec.Dot(d, d) < tinyFloat {
			return Vec{0, 1, 0}
		}
		return vec.Normalize(d)
	}
	onSegment := func(a, b Vec) Vec {
		ab := vec.Sub(b, a)
		k := 0.0
		if l := vec.Dot(ab, ab); l > tinyFloat {
			k = max(0, min(1, vec.Dot(vec.Sub(at, a), ab)/l))
		}
		return Vec{a[0] + ab[0]*k, a[1] + ab[1]*k, a[2] + ab[2]*k}
	}
	if len(t.Volumes) == 0 {
		if t.Hull != nil {
			return away(Vec{t.Feet[0], t.Feet[1] + t.Height/2, t.Feet[2]})
		}
		a, b := t.Segment()
		return away(onSegment(a, b))
	}
	local := t.toBody(at)
	bestGap, best := math.Inf(1), Vec{0, 1, 0}
	for _, v := range t.Volumes {
		switch {
		case len(v.Planes) > 0:
			outer, plane := math.Inf(-1), [4]float64{}
			for _, p := range v.Planes {
				if d := p[0]*local[0] + p[1]*local[1] + p[2]*local[2] - p[3]; d > outer {
					outer, plane = d, p
				}
			}
			if gap := math.Abs(outer); gap < bestGap {
				bestGap, best = gap, t.toWorldDirection(Vec{plane[0], plane[1], plane[2]})
			}
		case len(v.Triangles) > 0:
			var middle Vec
			for _, p := range v.Vertices {
				middle = plus(middle, p)
			}
			if n := len(v.Vertices); n > 0 {
				middle = scaled(middle, 1/float64(n))
			}
			if gap := vec.Length(vec.Sub(local, middle)); gap < bestGap {
				bestGap, best = gap, away(t.toWorld(middle))
			}
		default:
			near := onSegment(t.toWorld(v.A), t.toWorld(v.B))
			if gap := math.Abs(vec.Length(vec.Sub(at, near)) - v.Radius); gap < bestGap {
				bestGap, best = gap, away(near)
			}
		}
	}
	return best
}

// faceStep is how far beside a ray faceMet casts its two others, metres; faceDepth is how much nearer or farther they may meet
// the shape (a face turned some 84 degrees from the ray), past which they met another face.
const faceStep, faceDepth = 0.01, 0.1

// faceMet is the way out of the face a ray met at distance d on a made entity's shapes (Hull), whose faces are not to hand: the
// plane through that hit and the hits of two rays beside it. False for a body, and at an edge the rays beside it miss.
// A ray that starts within grow of a face meets the grown shapes at 0 or where it leaves them, which tells no face. That face is
// then the one the thin ray meets behind the start (the ray flies off it) or ahead of it.
func (t Target) faceMet(origin, direction Vec, d, grow float64) (Vec, bool) {
	if t.Hull == nil {
		return Vec{}, false
	}
	if grow > 0 {
		for _, way := range [2]Vec{scaled(direction, -1), direction} {
			at, _, ok := t.Trace(origin, way, grow*10) // a face turned up to some 84 degrees from the ray, as faceDepth
			if !ok {
				continue
			}
			if normal, ok := t.facePlane(origin, way, at, 0); ok && -vec.Dot(normal, way)*at < grow {
				return normal, true
			}
		}
	}
	if d <= 0 {
		return Vec{}, false
	}
	return t.facePlane(origin, direction, d, grow)
}

// facePlane is faceMet's plane through the hit at d and the hits of the two rays beside it, turned against the ray.
func (t Target) facePlane(origin, direction Vec, d, grow float64) (Vec, bool) {
	side := vec.Cross(direction, Vec{0, 1, 0})
	if vec.Dot(side, side) < tinyFloat { // straight up or down
		side = Vec{1, 0, 0}
	}
	side = vec.Normalize(side)
	beside := func(way Vec) (Vec, bool) { // from the hit to the one beside it
		for _, step := range [2]float64{faceStep, -faceStep} {
			at, _, ok := t.TraceGrown(Along(origin, way, step), direction, d+faceDepth, grow)
			if ok && at > d-faceDepth {
				return plus(scaled(way, step), scaled(direction, at-d)), true
			}
		}
		return Vec{}, false
	}
	a, okA := beside(side)
	b, okB := beside(vec.Cross(side, direction))
	if !okA || !okB {
		return Vec{}, false
	}
	normal := vec.Normalize(vec.Cross(a, b))
	if vec.Dot(normal, direction) > 0 {
		normal = scaled(normal, -1)
	}
	return normal, true
}

// toWorldDirection is a direction of the body's frame in the world: toWorld's turn alone. A pointer: a Target is large, and
// the hit tests turn many points of one.
func (t *Target) toWorldDirection(m Vec) Vec {
	if t.Turn != ([4]float64{}) {
		return rotated(t.Turn, m)
	}
	return yawed(math.Sin(t.Yaw), math.Cos(t.Yaw), m)
}

// yawed is m turned about +Y by the yaw whose sine is s and cosine c.
func yawed(s, c float64, m Vec) Vec { return Vec{m[0]*c + m[2]*s, m[1], -m[0]*s + m[2]*c} }

// rotated is v under the unit rotation q (x, y, z, w).
func rotated(q [4]float64, v Vec) Vec {
	u := Vec{q[0], q[1], q[2]}
	a := vec.Cross(u, v)
	b := vec.Cross(u, a)
	return Vec{v[0] + 2*(q[3]*a[0]+b[0]), v[1] + 2*(q[3]*a[1]+b[1]), v[2] + 2*(q[3]*a[2]+b[2])}
}

// botYaw is a bot's yaw in radians (its Yaw is in s16 turn units).
func botYaw(b *bots.Bot) float64 { return b.Yaw * 2 * math.Pi / 65536 }

// toWorld places a point of the body's frame in the world: the body faces (sin yaw, 0, cos yaw), as the mover does.
func (t *Target) toWorld(m Vec) Vec {
	return t.fromFeet(t.toWorldDirection(m))
}

// fromFeet is the world point d from the body's feet.
func (t *Target) fromFeet(d Vec) Vec {
	return Vec{t.Feet[0] + d[0], t.Feet[1] + d[1], t.Feet[2] + d[2]}
}

// toBody is toWorld's inverse: a world point in the body's frame (from its feet, turned back by its yaw).
func (t *Target) toBody(w Vec) Vec {
	return t.toBodyDirection(Vec{w[0] - t.Feet[0], w[1] - t.Feet[1], w[2] - t.Feet[2]})
}

// toBodyDirection is a world direction in the body's frame: toBody's turn without its move.
func (t *Target) toBodyDirection(w Vec) Vec {
	if q := t.Turn; q != ([4]float64{}) {
		return rotated([4]float64{-q[0], -q[1], -q[2], q[3]}, w)
	}
	s, c := math.Sin(t.Yaw), math.Cos(t.Yaw)
	return Vec{w[0]*c - w[2]*s, w[1], w[0]*s + w[2]*c}
}

// Trace is where a ray (unit direction) first meets the target within reach: the distance, whether the hit is at the
// head, ok false for a miss. A body with volumes is the nearest of them (the head where that volume is the head); a
// plain body is its capsule, a hit at or above the eye less its HeadBelow the head.
func (t Target) Trace(origin, direction Vec, reach float64) (distance float64, head bool, ok bool) {
	return t.TraceGrown(origin, direction, reach, 0)
}

// TraceGrown is Trace for a projectile of the given radius: every hit volume (capsule, hull or mesh) is grown by it, so the
// projectile hits what it passes within that far of. Only measured volumes are grown; the capsule of a body without any is
// left as it is.
func (t Target) TraceGrown(origin, direction Vec, reach, grow float64) (distance float64, head bool, ok bool) {
	distance, head, _, _, ok = t.traceCrit(origin, direction, reach, grow)
	return distance, head, ok
}

// traceCrit also returns the struck volume's part and critical multiplier, or a plain body's HeadCrit at its head.
func (t Target) traceCrit(origin, direction Vec, reach, grow float64) (distance float64, head bool, crit float64, region uint64, ok bool) {
	if t.Hull != nil { // a made entity: its model shapes thin (no head), its hit volumes grown (HullGrown)
		d, hit := t.Hull(origin, direction, reach)
		if grow > 0 && t.HullGrown != nil {
			if g, ok := t.HullGrown(origin, direction, reach, grow); ok && (!hit || g < d) {
				d, hit = g, true
			}
		}
		return d, false, 0, 0, hit && d <= reach
	}
	if len(t.Volumes) == 0 {
		a, b := t.Segment()
		d, hit := RayCapsule(origin, direction, a, b, t.Radius) // a plain body is not grown: its capsule is a stand-in, not a measured volume
		if !hit || d > reach {
			return 0, false, 0, 0, false
		}
		if origin[1]+direction[1]*d >= t.Feet[1]+t.Eye-t.HeadBelow {
			return d, true, t.HeadCrit, 0, true
		}
		return d, false, 0, 0, true
	}
	if d, v := t.nearestVolume(origin, direction, reach, grow); v != nil {
		return d, v.Head, v.Crit, v.Region, true
	}
	return 0, false, 0, 0, false
}

// reach is how far from its feet any point traceCrit meets of the body lies, a grow left out: its capsule's top or bottom end
// and radius, or each capsule volume's farther end and its radius, an end stretched by as much as a turn of Turn's size can
// stretch it (rotated is (1-n) v + n R v for |q|^2 = n). Infinite for a made entity's hull and a body with a hull or mesh volume:
// those casts are not bounded here. A cast's hit lies on its segment and within the capsule's radius of its axis, the ends of which
// toWorld puts at their lengths from the feet; the float64 cast's error, about 1e-6 m at worst (a near-parallel axis), is under
// reachSlack.
func (t *Target) reach() float64 {
	if t.Hull != nil {
		return math.Inf(1)
	}
	if len(t.Volumes) == 0 {
		return max(t.Radius, t.Height-t.Radius) + t.Radius
	}
	far, thick := 0.0, 0.0
	for i := range t.Volumes {
		v := &t.Volumes[i]
		if len(v.Planes) > 0 || len(v.Triangles) > 0 {
			return math.Inf(1)
		}
		far, thick = max(far, dot(v.A, v.A), dot(v.B, v.B)), max(thick, v.Radius)
	}
	stretch := 1.0
	if q := t.Turn; q != ([4]float64{}) {
		n := q[0]*q[0] + q[1]*q[1] + q[2]*q[2] + q[3]*q[3]
		stretch = math.Abs(1-n) + n
	}
	return math.Sqrt(far)*stretch + thick
}

// reachSlack is the room past a body's reach within which a step still casts at it (firstHit).
const reachSlack = 0.01

// rayVolume is where a ray first meets one hit volume grown by grow. Pointers: a Target and a Volume are large, and a trace
// tests every volume of the body. A meeting past reach may be answered as none.
func (t *Target) rayVolume(v *Volume, origin, direction Vec, reach, grow float64) (float64, bool) {
	switch {
	case len(v.Planes) > 0:
		return rayHull(t.toBody(origin), t.toBodyDirection(direction), v.Planes, grow)
	case len(v.Triangles) > 0 && grow > 0:
		from, along := t.toBody(origin), t.toBodyDirection(direction)
		if passesMesh(from, along, v.Vertices, reach, grow) {
			return 0, false
		}
		return rayMeshGrown(from, along, v.Vertices, v.Triangles, grow)
	case len(v.Triangles) > 0:
		return rayMesh(t.toBody(origin), t.toBodyDirection(direction), v.Vertices, v.Triangles)
	}
	return RayCapsule(origin, direction, t.toWorld(v.A), t.toWorld(v.B), v.Radius+grow)
}

// RegionAt is the part label of the volume a ray first meets within reach, grown by grow; 0 for none or a volume without one.
func (t Target) RegionAt(origin, direction Vec, reach, grow float64) uint64 {
	if _, v := t.nearestVolume(origin, direction, reach, grow); v != nil {
		return v.Region
	}
	return 0
}

func (t *Target) nearestVolume(origin, direction Vec, reach, grow float64) (float64, *Volume) {
	var best float64
	var volume *Volume
	for i := range t.Volumes {
		v := &t.Volumes[i]
		if d, hit := t.rayVolume(v, origin, direction, reach, grow); hit && d <= reach && (volume == nil || d < best) {
			best, volume = d, v
		}
	}
	return best, volume
}

// Gap is how far a point is from the target's surface, 0 inside: the nearest of its volumes, else its capsule.
func (t Target) Gap(point Vec) float64 {
	if len(t.Volumes) == 0 {
		a, b := t.Segment()
		return max(0, SegmentDistance(point, a, b)-t.Radius)
	}
	gap := math.Inf(1)
	for _, v := range t.Volumes {
		switch {
		case len(v.Planes) > 0:
			gap = min(gap, hullGap(t.toBody(point), v.Planes))
		case len(v.Triangles) > 0:
			gap = min(gap, meshGap(t.toBody(point), v.Vertices))
		default:
			gap = min(gap, max(0, SegmentDistance(point, t.toWorld(v.A), t.toWorld(v.B))-v.Radius))
		}
	}
	return gap
}

// rayHull is where a ray (unit direction) first meets a convex hull grown by grow, from outside; a ray from inside meets it at 0.
func rayHull(origin, direction Vec, planes [][4]float64, grow float64) (float64, bool) {
	enter, leave := 0.0, math.Inf(1)
	for _, p := range planes {
		dist := p[0]*origin[0] + p[1]*origin[1] + p[2]*origin[2] - (p[3] + grow)
		along := p[0]*direction[0] + p[1]*direction[1] + p[2]*direction[2]
		switch {
		case along == 0:
			if dist > 0 {
				return 0, false
			}
		case along < 0:
			enter = max(enter, -dist/along)
		default:
			leave = min(leave, -dist/along)
		}
		if enter > leave {
			return 0, false
		}
	}
	return enter, true
}

// rayMesh is where a ray (unit direction) first meets a triangle mesh, either side of a triangle (Moeller-Trumbore). A projectile's
// radius does not grow a mesh (HYPOTHESIS: the bodies' meshes are few and thin pieces; the client's swept test is not read).
func rayMesh(origin, direction Vec, vertices []Vec, triangles [][3]int32) (float64, bool) {
	best, met := 0.0, false
	for _, tr := range triangles {
		a, b, c := vertices[tr[0]], vertices[tr[1]], vertices[tr[2]]
		e1 := Vec{b[0] - a[0], b[1] - a[1], b[2] - a[2]}
		e2 := Vec{c[0] - a[0], c[1] - a[1], c[2] - a[2]}
		p := cross(direction, e2)
		det := dot(e1, p)
		if det == 0 {
			continue
		}
		s := Vec{origin[0] - a[0], origin[1] - a[1], origin[2] - a[2]}
		u := dot(s, p) / det
		if u < 0 || u > 1 {
			continue
		}
		q := cross(s, e1)
		v := dot(direction, q) / det
		if v < 0 || u+v > 1 {
			continue
		}
		if d := dot(e2, q) / det; d >= 0 && (!met || d < best) {
			best, met = d, true
		}
	}
	return best, met
}

// passesMesh reports whether a ray stays farther than grow from the ball round a mesh's corners all along reach, so that
// rayMeshGrown meets none of it there: a projectile's step is a metre or two, and most barriers are far from it. reachSlack is over
// the casts' rounding, as for a body's reach (Target.reach).
func passesMesh(origin, direction Vec, vertices []Vec, reach, grow float64) bool {
	if len(vertices) == 0 || math.IsInf(reach, 1) {
		return false
	}
	low, high := vertices[0], vertices[0]
	for _, v := range vertices[1:] {
		for k := range v {
			low[k], high[k] = min(low[k], v[k]), max(high[k], v[k])
		}
	}
	middle := Vec{(low[0] + high[0]) / 2, (low[1] + high[1]) / 2, (low[2] + high[2]) / 2}
	size := Vec{high[0] - low[0], high[1] - low[1], high[2] - low[2]}
	return SegmentDistance(middle, origin, Along(origin, direction, reach)) > math.Sqrt(dot(size, size))/2+grow+reachSlack
}

// rayMeshGrown is where a sphere of radius grow moving along a ray (unit direction) first touches a triangle mesh: each triangle's
// face moved out by grow on either side, and its edges as capsules of that radius (their ends cover the corners). 0 when the
// sphere starts touching one.
func rayMeshGrown(origin, direction Vec, vertices []Vec, triangles [][3]int32, grow float64) (float64, bool) {
	best, met := 0.0, false
	take := func(d float64, ok bool) {
		if ok && d >= 0 && (!met || d < best) {
			best, met = d, true
		}
	}
	for _, tr := range triangles {
		a, b, c := vertices[tr[0]], vertices[tr[1]], vertices[tr[2]]
		n := cross(Vec{b[0] - a[0], b[1] - a[1], b[2] - a[2]}, Vec{c[0] - a[0], c[1] - a[1], c[2] - a[2]})
		if l := math.Sqrt(dot(n, n)); l > 0 {
			for _, side := range [2]float64{grow / l, -grow / l} {
				off := Vec{n[0] * side, n[1] * side, n[2] * side}
				moved := []Vec{{a[0] + off[0], a[1] + off[1], a[2] + off[2]}, {b[0] + off[0], b[1] + off[1], b[2] + off[2]}, {c[0] + off[0], c[1] + off[1], c[2] + off[2]}}
				take(rayMesh(origin, direction, moved, [][3]int32{{0, 1, 2}}))
			}
		}
		take(RayCapsule(origin, direction, a, b, grow))
		take(RayCapsule(origin, direction, b, c, grow))
		take(RayCapsule(origin, direction, c, a, grow))
	}
	return best, met
}

func cross(a, b Vec) Vec {
	return Vec{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}

func dot(a, b Vec) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

// hullGap is how far a point is outside a hull's planes, 0 inside (the farthest plane: exact over a face, short of a corner).
func hullGap(point Vec, planes [][4]float64) float64 {
	gap := 0.0
	for _, p := range planes {
		gap = max(gap, p[0]*point[0]+p[1]*point[1]+p[2]*point[2]-p[3])
	}
	return gap
}

// meshGap is how far a point is from a mesh's nearest corner.
func meshGap(point Vec, vertices []Vec) float64 {
	gap := math.Inf(1)
	for _, c := range vertices {
		gap = min(gap, math.Hypot(math.Hypot(point[0]-c[0], point[1]-c[1]), point[2]-c[2]))
	}
	return gap
}
