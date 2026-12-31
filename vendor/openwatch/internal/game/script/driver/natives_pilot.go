// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"
	"openwatch/internal/game/barred"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// bodyPoseNative answers the config vars a graph reads about its own body, in every graph, as the client's own evaluators
// would for the entity (read from how the graph uses them; HYPOTHESIS, gap-hero-runtime: each evaluator reads the entity through the junk
// code's component lookup and holds no condition on the graph that asks, so the answer is the same in every graph, after
// LeSqueed's vm-casc-parser commit c6a7e5c6 natives_pilot.go, where only the graphs a hero's spec named were answered;
// refuted by a graph whose recorded prediction reads a null pose): STUConfigVarGetEntityYaw the yaw in degrees, in (-180, 180] (a
// facing of (sin yaw, 0, cos yaw): graph 0x48 builds that vector from it), STUConfigVarGetEntityPosition the position, STUConfigVarGetEntityBasePosition the
// body position a new entity is made at (the evaluator 0xCE6430 -> 0xD16460 answers Mover_BodyPosition 0xC371D0 for an entity
// with a mover: the feet raised by the mover's body offset, nodes.Movement.Lift, else the constants' natives.spawn_lift), STUConfigVarGetEntityForwardVector the forward axis (row 2 of 0xd1b5e0's matrix: the movement state's rotation +0x50, 0xc62760), STUConfigVarGetEntityUpVector the body's up
// axis (0xcee410: row 1 of it). CLIENT, run 20261102-233457-rotate_probe: looking straight down, Mei's preview columns (0x622 n42..45, her own #3192 = STUConfigVarGetEntityForwardVector of her pawn after the press-again n72) stand level, so that
// rotation is the yaw alone: both rows are level whatever the pitch (ex4 had them pitched, never checked on the client). The graph keeps the yaw (#1788, a synced variable) when its lock begins, and the client
// holds the view to it: with the server's null there the client turned the body to a yaw of 0. The yaw is the body's
// facing where it is given (a turn state or a view lock may hold it off the command's), else the command's.
//
// Of the body itself, or the player's own entity that possesses it: another entity's facts are the world's other answers
// (Fact's own cases, axisNative).
func (w *BodyWorld) bodyPoseNative(class string, cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	if instance == nil {
		return nil, false
	}
	switch class {
	case stuname.STUConfigVarGetEntityYaw, stuname.STUConfigVarGetEntityVisualYawInDegrees, stuname.STUConfigVarGetEntityPosition, stuname.STUConfigVarGetEntityBasePosition, stuname.STUConfigVarGetEntityForwardVector, stuname.STUConfigVarGetEntityUpVector, modelForwardClass:
	default:
		return nil, false
	}
	if entity := expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil)); entity != 0 && !w.isSelf(entity) &&
		!(w.Controller != 0 && entity == w.Controller) {
		return nil, false // another entity: the world's other answers
	}
	switch class {
	case stuname.STUConfigVarGetEntityUpVector:
		return expr.Vec3{Y: 1}, true // row 1 of an upright body's transform
	case stuname.STUConfigVarGetEntityPosition:
		if w.Origin == nil {
			return nil, true
		}
		return *w.Origin, true
	case stuname.STUConfigVarGetEntityBasePosition:
		if w.Origin == nil {
			return nil, true
		}
		// the client's Mover_BodyPosition (0xD16460 -> 0xC371D0 for an entity with a mover): the feet raised by the mover's
		// body offset, its live lift when the command gave it, else the constants' natives.spawn_lift (every 1.74 pogo)
		lift := instance.Comp.Names().SpawnLift()
		if w.Movement != nil && w.Movement.HasLift {
			lift = w.Movement.Lift
		}
		return expr.Vec3{X: w.Origin.X, Y: expr.F32(w.Origin.Y + lift), Z: w.Origin.Z}, true
	}
	yaw, faces := w.yawRadians() // radians: forward is (sin yaw, 0, cos yaw)
	if !faces {
		return nil, true
	}
	if class == modelForwardClass {
		return expr.Vec3{X: expr.F32(math.Sin(yaw)), Y: 0, Z: expr.F32(math.Cos(yaw))}, true
	}
	if class == stuname.STUConfigVarGetEntityForwardVector {
		if w.Facing != nil {
			return clientAxis(forwardAxis, int16(w.Facing[0])), true // the client's row 2 to the bit (bodyaxes.go)
		}
		return expr.Vec3{X: expr.F32(math.Sin(yaw)), Y: 0, Z: expr.F32(math.Cos(yaw))}, true
	}
	// STUConfigVarGetEntityYaw (0xCF3510 -> 0xD23300: atan2f 0x2500A04 times 57.29578 at 0xD23A8B) and STUConfigVarGetEntityVisualYawInDegrees, the yaw of the
	// entity's transform (0xCD4990: 0xC62940 turns the forward axis by the transform's rotation, drops y, atan2f(x, z),
	// times 57.29578 at 0xCD4CAE) both answer in DEGREES. A CreateEntity turn (m_rotationYaw) given one of them (Echo 0x19EB
	// n4, Gunship 0x11E0) is taken as radians by the client's creation (0x8F9ED0) all the same, so the server keeps the
	// degrees here and the radians there: the made entity turns as stock's does.
	// In (-180, 180], as the client's own view yaw is (its commands' are): the lock state moves her view from its yaw to
	// this one as plain numbers, so 321 for -39 made it turn a full circle (seen in the game).
	if w.Facing != nil {
		return yawDegrees(w.Facing[0]), true
	}
	return expr.F32(yaw * 180 / math.Pi), true
}

// The axes of an entity's transform: 0xd1b5e0 fills its 4x4 matrix for either class, whose evaluator gives one row, left
// (0xce8460) row 0 and forward (0xccdd80) row 2.
const (
	leftAxis    = stuname.STUConfigVarGetEntityLeftVector
	forwardAxis = stuname.STUConfigVarGetEntityForwardVector
)

// axisNative answers the left and forward axes of the graph's own body for every graph. A body
// turns about the vertical alone, so its up is (0, 1, 0) and its forward (sin yaw, 0, cos yaw), and its left, up
// cross forward, is (cos yaw, 0, -sin yaw): facing +Z, left is +X. Another entity's axes are a made entity's facing, else
// the yaw the match's facts give of a body it moves (EntityFacts.Yaw: a player's body, a training bot), else null. Without
// them the hook's pull (0x1C9 n0, ClampedDirection of the hooker's forward axis) took (0, 0, 1) for the hooker's facing and
// pulled toward world +Z whichever way he faced. The body's own facing has been answered before this (bodyPoseNative).
func (w *BodyWorld) axisNative(class string, cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	if class != leftAxis && class != forwardAxis {
		return nil, false
	}
	if instance != nil {
		if entity := expr.ToEntity(instance.Evaluate(cfg["m_entity"], nil)); entity != 0 && !w.isSelf(entity) {
			if w.Made != nil {
				if rows, ok := w.Made.(interface {
					Axis(entity uint32, forward bool) (expr.Vec3, bool)
				}); ok {
					if v, held := rows.Axis(entity, class == forwardAxis); held {
						return v, true // rows of its whole rotation (entities.entityWorld's answer)
					}
				}
				if yaw, ok := w.Made.Facing(entity); ok {
					return axisOf(class, yaw), true
				}
			}
			if facts, ok := w.otherFacts(entity); ok && facts.Yaw != nil {
				return axisOf(class, *facts.Yaw), true
			}
			return nil, true
		}
	}
	if w.Facing != nil {
		return clientAxis(class, int16(w.Facing[0])), true // the client's rows to the bit (bodyaxes.go)
	}
	yaw, faces := w.yawRadians()
	if !faces {
		return nil, true
	}
	return axisOf(class, yaw), true
}

// axisOf is the forward or the left axis of an entity that faces yaw, in radians.
func axisOf(class string, yaw float64) expr.Vec3 {
	s, c := math.Sin(yaw), math.Cos(yaw)
	if class == forwardAxis {
		return expr.Vec3{X: expr.F32(s), Z: expr.F32(c)}
	}
	return expr.Vec3{X: expr.F32(c), Z: expr.F32(0 - s)} // from 0: a yaw of 0 gives no negative zero
}

// barredBelowClass is STUConfigVarIsAboveKillVolume {m_point a point, m_maxDistanceToCheck a distance}: whether the way straight down from the point
// within the distance (unset: 20) is barred to a body. The client's evaluator 0xcee570 answers barred.Query (0xC1F280) with
// the cast on and no out. Graph 0C51 n109 asks it in the ascent: true is a pit, and n111, n115 and n116 then skip the glide to the
// target and the landing effect n18; 0xB2F n82 asks it of the mech's point (distance 0), and true takes no explosion.
const barredBelowClass = stuname.STUConfigVarIsAboveKillVolume

// barredBelowNative answers barredBelowClass; unanswered without a map.
func (w *BodyWorld) barredBelowNative(class string, cfg expr.Config, instance *runtime.Instance) (expr.Value, bool) {
	if class != barredBelowClass || w.Collision == nil || instance == nil {
		return nil, false
	}
	point, isVec := instance.Evaluate(cfg[stuname.M_point], nil).(expr.Vec3)
	if !isVec {
		return nil, false
	}
	distance := 20.0
	if d := cfg[stuname.M_maxDistanceToCheck]; d != nil {
		distance = expr.Float(instance.Evaluate(d, nil))
	}
	from := [3]float64{point.X, point.Y, point.Z}
	_, answer := barred.Query(w.barredHeight(), w.barredAreas(), w.barredCast(), from, [3]float64{point.X, point.Y - distance, point.Z})
	return answer, true
}

// barredAreas are the map's damage areas for barred.Query; nil on a map without them.
func (w *BodyWorld) barredAreas() barred.Areas {
	if areas, ok := w.Collision.(DamageAreaCollision); ok {
		return areas.DamageAreaEntry
	}
	return nil
}

// barredHeight is the map record's height for barred.Query (graph.Store.BarredHeight through the collision); barred.Height on a map
// without one.
func (w *BodyWorld) barredHeight() float64 {
	if areas, ok := w.Collision.(DamageAreaCollision); ok {
		return areas.BarredHeight()
	}
	return barred.Height
}

// barredCast is barred.Query's cast on the map's collision.
func (w *BodyWorld) barredCast() barred.Cast {
	return func(from, to [3]float64) ([3]float64, bool) {
		length := from[1] - to[1]
		if length <= 0 {
			return to, false
		}
		hit, ok := w.Collision.RayHit(from, [3]float64{0, -1, 0}, length, barred.Category, nil)
		if !ok {
			return to, false
		}
		return [3]float64{from[0], from[1] - hit.Distance, from[2]}, true
	}
}

// modelForwardClass is STUConfigVarGetEntityVisualForwardVector {m_entity (+0x10)}: row 2 of an entity's model transform. CODE 0xcd2d60 evaluates
// m_entity (unset: the null id 0x3241288), asks 0xd225a0(host, id, &matrix) and writes the vector at matrix+0x20
// (0xf67550 from rsp+0x70, the matrix at rsp+0x50); no entity (world lookup vt+0x168 or 0x182c470 fails) leaves it
// without a value. 0xd225a0 takes the model component (0x1b0a1e0); with no pose at +0x288 the matrix is the entity's
// transform at +0x60 (0xd22b92), which carries no view: the facing on the ground, unlike STUConfigVarGetEntityForwardVector's view branch.
// With a pose the root's rotation is taken (not read further; HYPOTHESIS: upright, same facing). Symmetra's teleporter
// graph 0x1571 n72 reads it of her body and flattens it (x, 0, z).
const modelForwardClass = stuname.STUConfigVarGetEntityVisualForwardVector
