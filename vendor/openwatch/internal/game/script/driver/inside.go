// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// InsideClass is STUConfigVarIsPointInArea {m_point, m_entity}: whether a position is inside the volume of any entity of a list.
const InsideClass = "STUConfigVarIsPointInArea"

// Inside is STUConfigVarIsPointInArea as query.inside answers it for the map's searches: the client's always writes (it fails only
// without an evaluation context), false after a list with no entity whose volume holds the position and true at
// the first that does; an invalid, unknown or volume-less entity does not count, so a list "of
// none" is false, not null. volume gives the boxes of the map area a placed entity names (nil: none). Unanswered,
// Symmetra's teleporter (1571 n72, !STUConfigVarIsPointInArea(param 120)) read null (nl3 census item 12). The position is read as the
// client's reads it (insidePosition).
func Inside(cfg expr.Config, instance *runtime.Instance, volume func(entity uint32) []graph.Box) bool {
	v := insidePosition(instance, instance.Evaluate(cfg["m_point"], nil))
	at := [3]float64{v.X, v.Y, v.Z}
	var list []expr.Value
	switch v := instance.EvaluateRef(cfg["m_entity"], nil).(type) {
	case expr.Array:
		list = v
	case nil:
	default:
		list = []expr.Value{v}
	}
	for _, v := range list {
		if entity := expr.ToEntity(v); expr.ValidEntity(entity) && volume != nil && graph.ContainedIn(volume(entity), at) {
			return true
		}
	}
	return false
}

// insidePosition is the position of STUConfigVarIsPointInArea as the client's reads its m_point: an entity value (type 0x0A) is
// the entity's position from the world (the context's vt+0xF0; the zero default when it has none), a vector is itself, an
// array its first element when that is a vector, anything else zero
// . Mercy's 0xCA n660 passes her own entity (STUConfigVarGetOwner) there; read as a vector only, it was the origin.
func insidePosition(instance *runtime.Instance, v expr.Value) expr.Vec3 {
	if e, isEntity := v.(expr.Entity); isEntity {
		if instance == nil || instance.Comp == nil || instance.Comp.World == nil {
			return expr.Vec3{}
		}
		return instance.Comp.World.Position(e.ID)
	}
	for {
		switch x := v.(type) {
		case expr.Vec3:
			return x
		case expr.Array:
			if len(x) == 0 {
				return expr.Vec3{}
			}
			v = x[0]
			continue
		}
		return expr.Vec3{}
	}
}
