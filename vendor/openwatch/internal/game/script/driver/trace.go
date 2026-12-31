// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// The world queries of the grapple (nodes.RayCaster, nodes.Sweeper) and the frames of the entities its catch is kept in
// (runtime.EntityFramer), on the body's map collision, after commit c6a7e5c6 (driver/physics.go,
// driver/matchfacts.go).
var (
	_ nodes.RayCaster      = (*BodyWorld)(nil)
	_ nodes.Sweeper        = (*BodyWorld)(nil)
	_ nodes.AttachTester   = (*BodyWorld)(nil)
	_ runtime.EntityFramer = (*BodyWorld)(nil)
	_ runtime.EyeWorld     = (*BodyWorld)(nil)
)

// EyePosition implements runtime.EyeWorld for the body itself: its feet and the eye's height (the start of its casts and
// tracks, StartPosition's answer); false for any other entity, whose eye this world does not know (after
// commit d938bc6c, driver/physics.go, where the other bodies' eyes came from the match).
func (w *BodyWorld) EyePosition(entity uint32) (expr.Vec3, bool) {
	if entity != w.body || w.Origin == nil {
		return expr.Vec3{}, false
	}
	eye := w.Eye
	if eye <= 0 {
		eye = eyeHeight
	}
	return expr.Vec3{X: w.Origin.X, Y: expr.F32(w.Origin.Y + eye), Z: w.Origin.Z}, true
}

// CastRay implements nodes.RayCaster: the map's collision with its objects along the line, in the category of the query's
// filter asset (castCategory), the entity met the map object whose shape it was; on a collision with the entity stage
// (EntityStage) a cast that names an asset meets the props and bodies its filter counts instead of every prop, and the entity
// met may be a body. A cast that names no asset meets no body (HYPOTHESIS: the client's filter for a cast with none is not
// read, gap-probe-filter); a world with no collision casts none.
func (w *BodyWorld) CastRay(q nodes.RayQuery) nodes.RayResult {
	if w.Collision == nil {
		return nodes.RayResult{}
	}
	d := [3]float64{q.End.X - q.Origin.X, q.End.Y - q.Origin.Y, q.End.Z - q.Origin.Z}
	length := math.Sqrt(d[0]*d[0] + d[1]*d[1] + d[2]*d[2])
	r := nodes.RayResult{Ran: true}
	if length <= 0 {
		return r
	}
	o, dir := [3]float64{q.Origin.X, q.Origin.Y, q.Origin.Z}, [3]float64{d[0] / length, d[1] / length, d[2] / length}
	if q.Nav {
		return w.navRay(o, dir, length)
	}
	var found Hit
	var ok bool
	category := w.castCategory(q.Asset)
	if now, present := w.Collision.(PresentStage); present && q.Present && q.Asset != 0 {
		found, ok = now.RayHitEntitiesNow(o, dir, length, q.Radius, category, q.Asset, q.Caster, q.Ignore, CastCorpses(q.Filter))
	} else if stage, staged := w.Collision.(EntityStage); staged && q.Asset != 0 {
		found, ok = stage.RayHitEntities(o, dir, length, q.Radius, category, q.Asset, q.Caster, q.Ignore, CastCorpses(q.Filter))
	} else if sweep, swept := w.Collision.(SweepingCollision); swept && q.Asset == 0 && q.Radius > 0 {
		// TrackRay sets the sweep radius independently of its filter asset.
		h, met := sweep.Sweep(o, vec3Array(q.End), [][3]float64{{}}, q.Radius, category, true)
		found, ok = Hit{Distance: h.Fraction * length, Object: h.Object, Surface: h.Normal, Contact: h.Point, Contacted: met}, met
	} else {
		found, ok = w.Collision.RayHit(o, dir, length, category, nil)
	}
	if !ok {
		return r
	}
	n := facingNormal(found, dir)
	r.Hit, r.Entity = true, found.Object
	r.Point = expr.Vec3{
		X: expr.F32(o[0] + dir[0]*found.Distance), Y: expr.F32(o[1] + dir[1]*found.Distance), Z: expr.F32(o[2] + dir[2]*found.Distance),
	}
	if found.Contacted { // a thick cast's hit point is where it touched the shape
		r.Swept, r.SweepTravel = true, found.Distance
		r.Point = expr.Vec3{X: expr.F32(found.Contact[0]), Y: expr.F32(found.Contact[1]), Z: expr.F32(found.Contact[2])}
	}
	r.Normal = expr.Vec3{X: expr.F32(n[0]), Y: expr.F32(n[1]), Z: expr.F32(n[2])}
	return r
}

// navRay answers a cast of m_type 1. CODE: the cast takes that type to the map's navigation (as
// mover/blinknav.go), so a hit is the way leaving the walkable mesh (0x1408 n168, n170: a charge stops short of an edge), not a surface.
// The server has no client navigation mesh here, so a hit is the ground along the ray falling or rising past navStep. On the collision
// a ray from the feet met the floor itself wherever it rose a centimetre, and stopped every charge after a metre (DATA: the bench).
// INFERRED: navStep, and that this stands in for the mesh's edge.
func (w *BodyWorld) navRay(o, dir [3]float64, length float64) nodes.RayResult {
	r := nodes.RayResult{Ran: true}
	last := o[1]
	for t := 0.25; t <= length; t += 0.25 {
		p := [3]float64{o[0] + dir[0]*t, last + navStep, o[2] + dir[2]*t}
		floor, ok := w.Collision.RayHit(p, [3]float64{0, -1, 0}, 2*navStep, 0, nil)
		if !ok {
			r.Hit, r.Point = true, expr.Vec3{X: expr.F32(p[0]), Y: expr.F32(last), Z: expr.F32(p[2])}
			r.Normal = expr.Vec3{X: expr.F32(-dir[0]), Z: expr.F32(-dir[2])}
			return r
		}
		last = p[1] - floor.Distance
	}
	return r
}

// navStep is the most the ground may rise or fall along a navigation ray between its samples.
const navStep = 0.9

// Sweep implements nodes.Sweeper on a collision that sweeps (SweepingCollision), in the query's category or, where it gives
// none, its filter asset's (castCategory); none (Ran false) on one that does not.
func (w *BodyWorld) Sweep(q nodes.SweepQuery) nodes.SweepResult {
	c, ok := w.Collision.(SweepingCollision)
	if !ok || len(q.Points) == 0 {
		return nodes.SweepResult{}
	}
	category := q.Category
	if category == 0 {
		category = w.castCategory(q.Asset)
	}
	points := make([][3]float64, len(q.Points))
	for i, p := range q.Points {
		points[i] = [3]float64{p.X, p.Y, p.Z}
	}
	hit, met := c.Sweep([3]float64{q.Origin.X, q.Origin.Y, q.Origin.Z}, [3]float64{q.End.X, q.End.Y, q.End.Z}, points, q.Radius,
		category, q.Touching)
	r := nodes.SweepResult{Ran: true, Hit: met}
	if met {
		r.Fraction, r.Entity = hit.Fraction, hit.Object
		r.Point = expr.Vec3{X: hit.Point[0], Y: hit.Point[1], Z: hit.Point[2]}
		r.Normal = expr.Vec3{X: hit.Normal[0], Y: hit.Normal[1], Z: hit.Normal[2]}
	}
	return r
}

// castCategory is the category a cast with the filter asset meets the map's triangles in: the asset's m_category folded
// on the hulls
// its layers name, as a projectile's sweep (rayfilter.Table.SweepCategory, the same cast), else 0, the collision's own (the
// shots' category). The layers are applied: Doomfist's slam ray (0x...2C, 0x1FDF, layers 0x14) met no team proxy face in
// the client (live 2026-12-02, King's Row), where the bare category met them and the server took the ring away from a jump
// off a ledge's proxy edge. HYPOTHESIS for an asset that leaves m_category out (the grapples' 0x...18 and 0x...12E, the
// line-of-sight 0x.2B and 0x.2D among them) and a cast with none: the shots' category, which the hooks of
// sessions measured (gap-probe-filter).
func (w *BodyWorld) castCategory(filter uint64) int {
	if _, ok := w.Filters.Category(filter); ok {
		return int(w.Filters.SweepCategory(filter))
	}
	return 0
}

// EntityFrame implements runtime.EntityFramer through the match's frames (Frames); a world with none does not know.
func (w *BodyWorld) EntityFrame(entity uint32) (expr.Frame, bool) {
	if w.Frames == nil {
		return expr.Frame{}, false
	}
	return w.Frames(entity)
}

// CarrierFrame implements nodes.CarrierFramer: the frame of an entity a placement aim found its floor on (CarrierFrames), else
// EntityFrame's.
func (w *BodyWorld) CarrierFrame(entity uint32) (expr.Frame, bool) {
	if w.CarrierFrames == nil {
		return w.EntityFrame(entity)
	}
	return w.CarrierFrames(entity)
}

func vec3Array(v expr.Vec3) [3]float64 { return [3]float64{v.X, v.Y, v.Z} }

func addVec(a, b expr.Vec3) expr.Vec3 { return expr.Vec3{X: a.X + b.X, Y: a.Y + b.Y, Z: a.Z + b.Z} }

func capsuleCategory(w *BodyWorld, q nodes.CapsuleQuery) int {
	if q.Category != 0 {
		return q.Category
	}
	return w.castCategory(q.Asset)
}

// Constants of the capsule probe's overlap: the sphere that may forbid the push-out has half the radius
// , and the rays reach that half radius plus 0.01 past the capsule (0.01 alone without a push-out).
const (
	overlapHalf = 0.5
	overlapSkin = 0.01
)

// Overlap implements nodes.CapsuleWorld as the client's: a ray from P
// up to the capsule top plus lift (lift = 0.5r+0.01 with the push-out allowed, 0.01 without); a hit blocks and the moved
// point is lift short of the hit. Without a hit the point is lift short of the ray's end (the capsule top) and a second ray
// from P down to the capsule bottom blocks when it hits (its branch for a hit fraction above 1 is never taken: the output
// starts at 1.0). Neither ray hit: the capsule overlap. Blocked with the
// push-out allowed: the sphere (centre the moved point, radius 0.5r, filter copied by; collector
// clears the flag) forbids the push-out when any shape is in it. The moved point is written back to P, the search
// places from it. Rays and shapes in the filter asset's category (castCategory); not ran on a collision that is none.
func (w *BodyWorld) Overlap(q nodes.CapsuleQuery, mayPush bool) (blocked, pushes bool, at expr.Vec3, ran bool) {
	c, ok := w.Collision.(CapsuleCollision)
	if !ok {
		return false, false, q.At, false
	}
	category := capsuleCategory(w, q)
	r := q.Radius
	half, lift := 0.0, overlapSkin
	if mayPush {
		half = r * overlapHalf
		lift = half + overlapSkin
	}
	p := q.At
	lower, upper := addVec(p, q.Low), addVec(p, q.High)
	// short is the point lift before end on the line from p (p itself when end is closer than lift).
	short := func(end expr.Vec3) expr.Vec3 {
		d := expr.Vec3{X: end.X - p.X, Y: end.Y - p.Y, Z: end.Z - p.Z}
		n := math.Sqrt(d.X*d.X + d.Y*d.Y + d.Z*d.Z)
		if n*n < lift*lift || n == 0 {
			return p
		}
		return expr.Vec3{X: end.X - d.X/n*lift, Y: end.Y - d.Y/n*lift, Z: end.Z - d.Z/n*lift}
	}
	ray := func(end expr.Vec3) (expr.Vec3, bool) {
		d := expr.Vec3{X: end.X - p.X, Y: end.Y - p.Y, Z: end.Z - p.Z}
		n := math.Sqrt(d.X*d.X + d.Y*d.Y + d.Z*d.Z)
		if n == 0 {
			return end, false
		}
		dir := [3]float64{d.X / n, d.Y / n, d.Z / n}
		hit, ok := c.RayHit(vec3Array(p), dir, n, category, nil)
		if !ok {
			return end, false
		}
		return expr.Vec3{X: p.X + dir[0]*hit.Distance, Y: p.Y + dir[1]*hit.Distance, Z: p.Z + dir[2]*hit.Distance}, true
	}
	why := "free"
	top := addVec(upper, expr.Vec3{Y: lift + r})
	if hit, ok := ray(top); ok {
		blocked, at, why = true, short(hit), "upray"
	} else {
		at = short(top)
		if _, blocked = ray(addVec(lower, expr.Vec3{Y: -r})); blocked {
			why = "downray"
		}
	}
	if !blocked {
		if blocked = !c.CapsuleFree(vec3Array(lower), vec3Array(upper), r, category); blocked {
			why = "overlap"
		}
	}
	pushes = mayPush
	if blocked && mayPush && !c.CapsuleFree(vec3Array(at), vec3Array(at), half, category) {
		pushes, why = false, why+"+sphere"
	}
	if q.Why != nil {
		*q.Why = why
	}
	return blocked, pushes, at, true
}

// PushOut implements nodes.CapsuleWorld on a CapsuleCollision (CapsuleFree's category); false on a collision that is none.
func (w *BodyWorld) PushOut(q nodes.CapsuleQuery) (expr.Vec3, bool) {
	c, ok := w.Collision.(CapsuleCollision)
	if !ok {
		return q.At, false
	}
	p, moved := c.PushOut(vec3Array(q.At), vec3Array(q.Low), vec3Array(q.High), q.Radius, capsuleCategory(w, q))
	return expr.Vec3{X: p[0], Y: p[1], Z: p[2]}, moved
}
