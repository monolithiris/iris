// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/expr"
)

// The grapple's aim start and the fan of offset sweeps round its main ray, as the client's AimStart and tick
// run them, after commit c6a7e5c6 (nodes/grapple_fan.go), read
// again in the 1.74 client. The record's fields (the client's offsets): +0x188 aim_offset m_startPosOffsetAimSpace, +0x190 aim_clip
// m_doCollisionToOffset, +0x198 aim_flatten m_projectToTravelUp, +0x1A0 fan_count m_extraCasts, +0x1A8 fan_offset m_extraCastRadius, +0x1B0 normal_limit
// m_extraCastMaxYNormal, +0x1C0 aim_clip_radius m_collisionRadius. MEASURED (graph cache, decoder 30): the class has two nodes in the install,
// graph 0x5A n1, which sets none of them, and graph 0x14E4 n1, which sets the offset to the variable v682, the clip, its
// radius 0.05, the flattening, four sweeps 0.3 m out and the limit 0.766.

// aimStart is where the throw's ray starts: the eye (the path of a record with neither m_weaponAim
// nor m_travelDir, the install's two: both null in the graph cache), moved by the offset m_startPosOffsetAimSpace in the aim's frame
// (basis: x = up x aim, y = aim x x, z = aim; x = (1, 0, 0) and y = (0, 1, 0) when one has no
// length) when the offset is not zero. With m_doCollisionToOffset a sphere of radius m_collisionRadius is swept from the eye to that
// point and the start stops where it meets
// something; then with m_projectToTravelUp the part along the aim is taken out of the move,
// so the start stays in the plane through the eye square to the aim. HYPOTHESIS (gap-grapple): the clip sweep does not take a shape it starts
// in contact with (its query's +0x19A is not set; refuted by a client start that stays at the eye with
// the eye inside a wall's skin).
func (g *grapple) aimStart(eye, aim expr.Vec3) expr.Vec3 {
	offset, ok := g.Evaluate(g.field("aim_offset"), false).(expr.Vec3)
	if !ok || offset == (expr.Vec3{}) {
		return eye
	}
	x, ok := vUnit(vCross(expr.Vec3{Y: 1}, aim))
	if !ok {
		x = expr.Vec3{X: 1}
	}
	y, ok := vUnit(vCross(aim, x))
	if !ok {
		y = expr.Vec3{Y: 1}
	}
	to := vAdd(eye, vAdd(vAdd(vScale(x, offset.X), vScale(y, offset.Y)), vScale(aim, offset.Z)))
	if !expr.Truthy(g.Evaluate(g.field("aim_clip"), false)) {
		return to
	}
	if sweeper, ok := g.Inst.Comp.World.(Sweeper); ok {
		hit := sweeper.Sweep(SweepQuery{Caster: g.Inst.Comp.Entity, Origin: eye, End: to, Points: []expr.Vec3{{}},
			Radius: g.number("aim_clip_radius"), Category: g.names().ClipCategory})
		if hit.Ran && hit.Hit {
			to = vAdd(eye, vScale(vSub(to, eye), hit.Fraction))
		}
	}
	if expr.Truthy(g.Evaluate(g.field("aim_flatten"), false)) {
		d := vSub(to, eye)
		to = vAdd(eye, vSub(d, vScale(aim, vDot(d, aim))))
	}
	return to
}

// normalLimit is the highest normal's y a hit may have to be taken (m_extraCastMaxYNormal, the tick's +0x1B0, with the default
// nodes.grapple.normal_limit_default).
func (g *grapple) normalLimit() float64 {
	if g.field("normal_limit") == nil {
		return g.names().NormalLimitDefault
	}
	return g.number("normal_limit")
}

// fan is the tick's fan: m_extraCasts sweeps round the main ray from the start from to from + dir *
// length. The first offset is the direction crossed with the up ((0, 0, 1) when the direction's y is within
// nodes.grapple.up_tolerance of 1), as long as m_extraCastRadius (nodes.grapple.fan_offset_default when the node leaves it out); each
// next is the last turned about the direction by 2 pi / count (the quaternion (dir sin(pi/count), cos(pi/count)), applied as
// v + 2 q x (q x v + w v)). For each: a ray from the start to the start plus the offset; when it
// meets nothing, the segment from the start to the start plus the offset is swept along the main ray (: the query's
// points 0 and the offset, radius 0, its byte +0x19A set, so a shape the segment starts in contact with is a hit at
// fraction 0). The first sweep whose hit has a normal's y under the limit, passes the attach test and lies past
// nodes.grapple.fan_least (fraction times length) at a fraction over nodes.grapple.fan_least_fraction is taken (
// ), with its point, normal and entity.
func (g *grapple) fan(caster RayCaster, from, dir expr.Vec3, length, limit float64) (grappleHit, bool) {
	count := expr.Int(g.Evaluate(g.field("fan_count"), false))
	sweeper, ok := g.Inst.Comp.World.(Sweeper)
	if count <= 0 || !ok {
		return grappleHit{}, false
	}
	n := g.names()
	size := n.FanOffsetDefault
	if g.field("fan_offset") != nil {
		size = g.number("fan_offset")
	}
	half := expr.F32(math.Pi / float64(count))
	sin, cos := math.Sin(half), math.Cos(half)
	q := vScale(dir, sin)
	up := expr.Vec3{Y: 1}
	if math.Abs(dir.Y-1) <= n.UpTolerance {
		up = expr.Vec3{Z: 1}
	}
	offset, ok := vUnit(vCross(dir, up))
	if !ok {
		return grappleHit{}, false
	}
	offset = vScale(offset, size)
	end := vAdd(from, vScale(dir, length))
	ignore := []uint32{g.Inst.Comp.Entity}
	for i := 0; i < count; i++ {
		this := offset
		t := vAdd(vCross(q, offset), vScale(offset, cos))
		offset = vAdd(offset, vScale(vCross(q, t), 2))
		clear := caster.CastRay(RayQuery{Caster: g.Inst.Comp.Entity, Origin: from, End: vAdd(from, this), Ignore: ignore,
			Filter: g.filter, Asset: g.asset})
		if clear.Ran && clear.Hit {
			continue
		}
		hit := sweeper.Sweep(SweepQuery{Caster: g.Inst.Comp.Entity, Origin: from, End: end, Points: []expr.Vec3{{}, this},
			Filter: g.filter, Asset: g.asset, Touching: true})
		if !hit.Ran || !hit.Hit || !(hit.Normal.Y < limit) || !g.attachable(hit.Entity) {
			continue
		}
		if hit.Fraction*length > n.FanLeast && hit.Fraction > n.FanLeastFraction {
			return grappleHit{distance: hit.Fraction * length, point: hit.Point, normal: hit.Normal, entity: hit.Entity, stage: "fan"}, true
		}
	}
	return grappleHit{}, false
}

func vAdd(a, b expr.Vec3) expr.Vec3 { return expr.Vec3{X: a.X + b.X, Y: a.Y + b.Y, Z: a.Z + b.Z} }
func vSub(a, b expr.Vec3) expr.Vec3 { return expr.Vec3{X: a.X - b.X, Y: a.Y - b.Y, Z: a.Z - b.Z} }
func vScale(a expr.Vec3, k float64) expr.Vec3 {
	return expr.Vec3{X: a.X * k, Y: a.Y * k, Z: a.Z * k}
}
func vDot(a, b expr.Vec3) float64 { return a.X*b.X + a.Y*b.Y + a.Z*b.Z }
func vCross(a, b expr.Vec3) expr.Vec3 {
	return expr.Vec3{X: a.Y*b.Z - a.Z*b.Y, Y: a.Z*b.X - a.X*b.Z, Z: a.X*b.Y - a.Y*b.X}
}

// vUnit is v made a unit vector; false for a vector too short to make one (a squared length under 2^-119).
func vUnit(v expr.Vec3) (expr.Vec3, bool) {
	sq := vDot(v, v)
	if sq < 1.1754944e-36 {
		return v, false
	}
	return vScale(v, 1/math.Sqrt(sq)), true
}
