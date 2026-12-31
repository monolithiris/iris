// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

// insideClass (client 0xce7d20) asks whether m_point lies in the volume of at least one entity of m_entity. The client's position is the
// origin when unset. It walks m_entity as a list and puts each valid entity that has a volume component (0xdb46b0: its tags name an area
// of the map) to 0xdb4e40; the first yes answers. An entity that is invalid, unknown or without a volume does not count, so an
// empty list gives false. The shape test is graph.Box.Contains (the client's shape tests, vt+8 of each shape). The position is
// read as the client's 0x8F6DE0 reads it (insidePosition).
const insideClass = "STUConfigVarIsPointInArea"

// Volumes is a World whose entities have volumes; insideClass is answered only in one.
type Volumes interface {
	// Volume is the entity's volume, boxes in world space; nil for none.
	Volume(entity uint32) []graph.Box
}

// inside answers insideClass.
func inside(w World, cfg expr.Config, a Asker) (expr.Value, bool) {
	volumes, ok := w.(Volumes)
	if !ok {
		return nil, false
	}
	at := insidePosition(w, a.Evaluate(cfg["m_point"]))
	var entities expr.Array
	switch list := a.EvaluateRef(cfg["m_entity"]).(type) {
	case nil:
	case expr.Array:
		entities = list
	default:
		entities = expr.Array{list}
	}
	for _, v := range entities {
		if entity := expr.ToEntity(v); expr.ValidEntity(entity) && graph.ContainedIn(volumes.Volume(entity), at) {
			return true, true
		}
	}
	return false, true
}

// insidePosition is the position of STUConfigVarIsPointInArea as the client's 0x8F6DE0 reads its m_point: an entity value (type 0x0A) is
// the entity's position from the world (the context's vt+0xF0: here the feet of a body, bot or made entity the world has facts
// of; zero for one it does not know, the default), a vector is itself, an array its first element when that is a vector
// (0xF65E70), anything else zero (xmmword 0x3241710). Mercy's 0xCA n660 passes her own entity there (driver.Inside reads it so
// too).
func insidePosition(w World, v expr.Value) [3]float64 {
	if e, isEntity := v.(expr.Entity); isEntity {
		if f, known := w.Facts(e.ID); known {
			return f.Position
		}
		return [3]float64{}
	}
	for {
		switch x := v.(type) {
		case expr.Vec3:
			return [3]float64{x.X, x.Y, x.Z}
		case expr.Array:
			if len(x) == 0 {
				return [3]float64{}
			}
			v = x[0]
			continue
		}
		return [3]float64{}
	}
}
