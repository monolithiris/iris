// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import "math"

// ClearPlaceClass is STUConfigVarGetEntityProjectedPosition, where an entity's feet can go towards a point
// (schema fields: m_entity, m_displacementOffsetWS an offset, m_targetPosWS a
// point, m_simpleProjectionRadiusOverride +0x28 a float, m_isCrouching +0x30 a bool, m_iterations +0x38 an int (default 10), m_simpleCastProjection +0x48 a bool).
// CODE: the entity m_entity names is looked up (ctx vt+0x60 vt+0x168); not found: no value.
// The base point is the entity's world place: component 1 local transform +0x110 (its translation +0x20)
// through the parent chain +0x288; m_targetPosWS set is the goal point,
// else m_displacementOffsetWS set is an offset from it. An entity without a mover answers that point.
// With a mover, m_simpleCastProjection true casts from the
// body towards the goal raised the same, and answers the cast's stop point
// less the body offset: the feet where the body stops. False runs the mover
// over the move from the feet (goal - feet, or the offset) and answers its end feet.
// Reinhardt's pin end (0x7D n1193 / n1197) asks it with neither point nor offset: the feet where they stand.
// With neither (Reinhardt's uses: only +0x10, +0x40, +0x48 set), the offset slot [rsp+0x60] is read unset (/;
// the slot holds the spilled context pointer r15) by both branches: no defined move.
// HYPOTHESIS: that is no move, the feet; the mover's slide is not run here (no collision for the false branch); the body
// offset of another entity is the constants' spawn lift.
const ClearPlaceClass = "STUConfigVarGetEntityProjectedPosition"

func clearPlace(o Config, ctx Context) (Value, bool) {
	entity := ToEntity(Evaluate(o["m_entity"], ctx))
	if !ValidEntity(entity) || !ctx.EntityValid(entity) {
		return nil, true
	}
	feet := ctx.Position(entity)
	var move Vec3
	if goal, ok := Evaluate(o["m_targetPosWS"], ctx).(Vec3); ok && o["m_targetPosWS"] != nil {
		move = Vec3{X: goal.X - feet.X, Y: goal.Y - feet.Y, Z: goal.Z - feet.Z}
	} else if offset, ok := Evaluate(o["m_displacementOffsetWS"], ctx).(Vec3); ok && o["m_displacementOffsetWS"] != nil {
		move = offset
	}
	end := Vec3{X: F32(feet.X + move.X), Y: F32(feet.Y + move.Y), Z: F32(feet.Z + move.Z)}
	length := math.Sqrt(dot(move, move))
	if !Truthy(Evaluate(o["m_simpleCastProjection"], ctx)) || length == 0 {
		return end, true
	}
	lift := 0.0
	if n := ctx.Names(); n != nil {
		lift = n.SpawnLift()
	}
	from := Vec3{X: feet.X, Y: feet.Y + lift, Z: feet.Z}
	to := Vec3{X: end.X, Y: end.Y + lift, Z: end.Z}
	d, known := rayDistanceIn(ctx, from, to, entity, nil)
	if !known || d >= length {
		return end, true
	}
	f := d / length
	return Vec3{X: F32(feet.X + move.X*f), Y: F32(feet.Y + move.Y*f), Z: F32(feet.Z + move.Z*f)}, true
}
