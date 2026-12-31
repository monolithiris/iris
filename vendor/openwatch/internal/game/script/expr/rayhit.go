// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"math"

	"openwatch/internal/game/script/data"
)

// RayHitClass is STUConfigVarGetPositionViaRayCast, where a ray from m_startPos (+0x10) towards m_endPos (+0x18) stops:
// RayDistanceClass's query with its answer a point. CODE: no answer where the context has no world to cast in (ctx vt+0x30,
// vt+0x90 is-a); the instigator m_instigator is looked up in the world's entity table (none when
// invalid or not found) and goes with m_filter (+0x28) into the query; both points are vectors with the zero vector
// for none, each axis held within [-2000, 2000]; the line cast then answers
// the hit point, or the end point when nothing is hit. The server takes the point the ray's distance reaches along the line.
// Zarya's kill-cam camera 0x3035 n161 asks it; the other users are mode graphs.
const RayHitClass = "STUConfigVarGetPositionViaRayCast"

func rayHit(o Config, ctx Context) (Value, bool) {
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
	line := Vec3{X: to.X - from.X, Y: to.Y - from.Y, Z: to.Z - from.Z}
	length := math.Sqrt(dot(line, line))
	if length == 0 || d >= length {
		return Vec3{X: F32(to.X), Y: F32(to.Y), Z: F32(to.Z)}, true
	}
	f := math.Max(d, 0) / length
	return Vec3{X: F32(from.X + line.X*f), Y: F32(from.Y + line.Y*f), Z: F32(from.Z + line.Z*f)}, true
}
