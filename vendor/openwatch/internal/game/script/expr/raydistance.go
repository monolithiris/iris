// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"math"

	"openwatch/internal/game/script/data"
)

// RayDistanceClass is how far a ray from m_startPos (+0x10) towards m_endPos (+0x18) runs before the world stops it
// . Both points are vectors with the zero vector for none
// , each axis held within [-2000, 2000]; the entity m_instigator
// is looked up in the world's entity table and goes
// into the query with m_filter (m_filter, +0x28) through; the line cast is. The answer (a
// float) is the length from the start to the hit point, or to the end when nothing is hit; a squared length within
// 1.1754944e-36 gives 0. The client takes the square root by
// server's exact root differs from it in the last bits. No answer where the client has no world to cast in (ctx vt+0x30,
// vt+0x90 of the is-a).
const RayDistanceClass = "STUConfigVarGetDistanceViaRayCast"

// RayDistancer is a context whose world casts a line ray: the distance from from towards to that the ray runs, the
// instigator going through it; known false when the world casts no rays.
type RayDistancer interface {
	RayDistance(from, to Vec3, instigator uint32, filter data.Object) (distance float64, known bool)
}

func rayDistanceIn(ctx Context, from, to Vec3, instigator uint32, filter data.Object) (float64, bool) {
	r, ok := ctx.(RayDistancer)
	if !ok {
		return 0, false
	}
	return r.RayDistance(from, to, instigator, filter)
}

// RayDistance implements RayDistancer through the context underneath.
func (c overlayContext) RayDistance(from, to Vec3, instigator uint32, filter data.Object) (float64, bool) {
	return rayDistanceIn(c.Context, from, to, instigator, filter)
}

// RayDistance implements RayDistancer through the context underneath.
func (f foldContext) RayDistance(from, to Vec3, instigator uint32, filter data.Object) (float64, bool) {
	return rayDistanceIn(f.Context, from, to, instigator, filter)
}

func clampWorld(v Vec3) Vec3 {
	held := func(x float64) float64 { return math.Max(-2000, math.Min(2000, x)) }
	return Vec3{X: held(v.X), Y: held(v.Y), Z: held(v.Z)}
}

func rayDistance(o Config, ctx Context) (Value, bool) {
	if _, ok := ctx.(RayDistancer); !ok {
		return nil, false
	}
	instigator := uint32(0)
	if e := ToEntity(Evaluate(o["m_instigator"], ctx)); ValidEntity(e) {
		instigator = e
	}
	from, _ := Evaluate(o["m_startPos"], ctx).(Vec3)
	to, _ := Evaluate(o["m_endPos"], ctx).(Vec3)
	from, to = clampWorld(from), clampWorld(to)
	d, ok := rayDistanceIn(ctx, from, to, instigator, data.Obj(o["m_filter"]))
	if !ok {
		return nil, false
	}
	if d*d <= 1.1754943508222875e-36 {
		d = 0
	}
	return F32(d), true
}
