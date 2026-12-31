// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

// RayQuery is one ray as a state asks it.
type RayQuery struct {
	// Caster is the entity the state belongs to.
	Caster uint32
	// Origin and End are the ray's two points; Radius is a sphere's (0: a line), which widens the bodies the ray meets (the
	// map's own faces are met by the line, as match.castRay meets them).
	Origin, End expr.Vec3
	Radius      float64
	// Ignore are the entities the ray goes through (the caster among them).
	Ignore []uint32
	// Include are the entities the ray meets whatever its filter takes: a TrackRay's m_forceIncludeEntities (m_forceIncludeEntities,
	// names), which the client's cast puts in the query's second entity list, not in the ignored one.
	Include []uint32
	// Filter is the node's filter as the data has it (masks, tags and an asset), nil for none; Asset is the asset the filter
	// names (0: none), whose category the world casts in (driver.BodyWorld.castCategory) and whose entity stage decides the
	// props and bodies it meets (driver.EntityStage); the node's own masks are not applied (gap-probe-filter).
	Filter data.Object
	Asset  uint64
	// Nav is the node's m_type 1: a cast over the map's navigation, not its surfaces (driver.BodyWorld.navRay).
	Nav bool
	// Present is a TrackRay whose m_rewindTargetsIfPlayerControlled (+0x15A) is 0: it meets the bodies where they stand now, not
	// where its player's client drew them. CODE: the cast hands the answer of slot 58 (: the flag and a player
	// check) to the query slot 59, which runs the player's view query only when it is set,
	// else the present query.
	Present bool
}

// RayResult is what the world found. Ran says the world did the cast at all; the rest holds when it did.
type RayResult struct {
	Ran, Hit bool
	// Entity is the entity the client's hit record names: a body, or the map
	// object whose shape the ray met; 0 for the map's own geometry or nothing.
	Entity        uint32
	Point, Normal expr.Vec3
	// SweepTravel is the travel of the sphere center, apart from the surface contact.
	SweepTravel float64
	Swept       bool
}

// RayCaster is a world that casts a state's ray against the map and its objects.
type RayCaster interface {
	CastRay(q RayQuery) RayResult
}

var _ expr.RayDistancer = (*InstanceContext)(nil)

// RayDistance implements expr.RayDistancer (STUConfigVarGetDistanceViaRayCast): the world's line cast from from to to with the filter (its asset,
// m_rayCastType.m_rayCastType, the category, as the RayCast states cast), the instigator going through; the length to the hit
// point, or to the end when nothing is hit. Not known in a world that is no RayCaster or that ran no cast. The answer is
// read when evaluated and watches nothing (no poll): the client's evaluator reads no variable either.
func (c *InstanceContext) RayDistance(from, to expr.Vec3, instigator uint32, filter data.Object) (float64, bool) {
	c.unrecorded()
	w, ok := c.inst.Comp.World.(RayCaster)
	if !ok {
		return 0, false
	}
	// Present: the client's evaluators cast through the present
	// query, which hands the cast no rewind context.
	q := RayQuery{Caster: c.inst.Comp.Entity, Origin: from, End: to, Filter: filter, Present: true,
		Asset: data.GUID(data.Obj(data.Obj(filter)["m_rayCastType"])["m_rayCastType"])}
	if instigator != 0 {
		q.Ignore = []uint32{instigator}
	}
	r := w.CastRay(q)
	if !r.Ran {
		return 0, false
	}
	end := to
	if r.Hit {
		end = r.Point
	}
	dx, dy, dz := end.X-from.X, end.Y-from.Y, end.Z-from.Z
	return math.Sqrt(dx*dx + dy*dy + dz*dz), true
}
