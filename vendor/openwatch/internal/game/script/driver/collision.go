// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/placement"
	"openwatch/internal/game/script/data"
	"openwatch/internal/vec"
)

// Hit is where a ray met the map's collision.
type Hit struct {
	Distance float64
	// Normal is the triangle's stored normal.
	Normal [3]float64
	// A, B and C are the triangle's corners.
	A, B, C [3]float64
	// Object is the entity of the map object whose shape the ray met (0: the map's own geometry), or of the body an
	// EntityStage met.
	Object uint32
	// Surface is the outward normal of a shape that is no triangle (a body's capsule), zero for a triangle's hit.
	Surface [3]float64
	// Contact is the point on the met shape's surface when the cast had a radius and met a round shape (Contacted): the
	// client's shape cast reports the contact point on the target, the witness on it plus its normal times its radius (CODE,
	// contacts.CastResult.Point), not the swept sphere's centre; for a ray the two are one.
	Contact   [3]float64
	Contacted bool
}

// PropPassing is a collision whose rays can pass the breakable props (a fence, a railing, crates).
type PropPassing interface {
	RayHitPastProps(origin, direction [3]float64, length float64) (Hit, bool)
}

// Collision is what the body's world asks of the map's collision.
type Collision interface {
	// RayHit is the first surface of the category along direction from origin within length that ignore (given a
	// triangle's stored normal) does not skip; false when nothing is in the way. Category 0 is the casts' own (the shots'
	// category, the one a cast with no filter category takes).
	RayHit(origin, direction [3]float64, length float64, category int, ignore func(normal [3]float64) bool) (Hit, bool)
}

// DamageAreaCollision is a Collision that also knows the map's damage areas.
type DamageAreaCollision interface {
	Collision
	// DamageAreaEntry is the highest point at which the segment enters a damage area the query counts; false when it enters none.
	DamageAreaEntry(from, to [3]float64) ([3]float64, bool)
	// BarredHeight is the map record's height under which the query bars every point (barred.Height when the map gives none).
	BarredHeight() float64
}

// SweptCollision is a Collision with what a placement needs besides plain rays: swept spheres, a swept capsule, and rays that
// tell the surface they meet. With a Collision that only casts rays the placement state waits.
type SweptCollision interface {
	Collision
	PlacementScene() placement.Scene
}

// TeamSweptCollision is a SweptCollision whose placement scene can cast as one category (placement.OnWorldAs): the aim
// finder's, as the body's team (BodyWorld.FindAim).
type TeamSweptCollision interface {
	PlacementSceneAs(category int) placement.Scene
}

// EntityStage is a Collision whose casts also run a cast filter's entity stage: the map's triangles of the category, and the
// entities the filter asset counts and meets (the intact breakable props, the bodies), nearest first, leaving out the caster
// and the entities of ignore; radius widens the bodies (a sphere's cast: the map's own faces are met by the line); corpses
// says the dead bodies are met too (CastCorpses). A Collision without it meets the map and its objects alone.
type EntityStage interface {
	Collision
	RayHitEntities(origin, direction [3]float64, length, radius float64, category int, asset uint64, caster uint32,
		ignore []uint32, corpses bool) (Hit, bool)
}

// PresentStage is an EntityStage that can also meet the bodies where they stand now, for a cast that is not run on its player's
// view (nodes.RayQuery.Present). An EntityStage without it runs every cast as RayHitEntities does.
type PresentStage interface {
	RayHitEntitiesNow(origin, direction [3]float64, length, radius float64, category int, asset uint64, caster uint32,
		ignore []uint32, corpses bool) (Hit, bool)
}

// CastCorpses reports whether a cast with the node's filter (nodes.RayQuery.Filter: its STUConfigVarFilter, nil for none) meets
// the dead bodies: a cast with no node filter meets them, and one with a filter only when it asks for the dead (AsksDead), which
// for a node with a filter is the search's rule for a dead candidate (query.Search; a search with no filter skips the dead). CODE: the cast's entity callback runs, before the asset's entries
// , the node's filter kept at query +0x1E0 on each entity (its +0x150 with the
// entity's id); neither that path nor the proxy test nor the receiver reads the dead bit itself.
// INFERRED: the node filter's test of a dead entity is the search's rule (not read). MEASURED (classdump of the collected
// graphs, 115 filters of STUStatescriptActionSingleRaycast, STUStatescriptStateRaycast, STUStatescriptStateTrackRay): none
// asks for the dead; 30 refuse the dead bit by their reject mask (0x14 or 0x10); Sigma's barrier's 0x1A2A n24 (0x...11D) has
// masks of 0. Before (F-2410), every cast skipped the dead bodies, the ones with no node filter (the flight's hover cast, the
// RayCast action without m_castFilter) among them.
func CastCorpses(filter data.Object) bool { return filter == nil || AsksDead(filter) }

// SweepingCollision is a Collision that also sweeps convex shapes, points with a radius moved from start to end (the grapple's fan
// and aim start, nodes.Sweeper): in the category given (0: the casts' own), taking a shape the sweep starts in contact with as a
// hit at fraction 0 when touching. A Collision without it sweeps nothing, and the states that sweep leave it undone.
type SweepingCollision interface {
	Collision
	Sweep(start, end [3]float64, points [][3]float64, radius float64, category int, touching bool) (SweepHit, bool)
}

// SweepHit is what a sweep met: the fraction of the move, the contact's point and normal, and the map object whose shape it was
// (0: the map's own geometry).
type SweepHit struct {
	Fraction      float64
	Point, Normal [3]float64
	Object        uint32
}

// SphereCollision is a collision that sweeps a sphere: the distance a sphere of radius moves from origin along
// direction (a unit vector) within length before it meets a surface, the point of contact and the surface's normal.
type SphereCollision interface {
	SphereHit(origin, direction [3]float64, length, radius float64) (distance float64, point, normal [3]float64, ok bool)
}

// facingNormal is the unit normal of a collision triangle, on the side a ray along direction came from.
func facingNormal(h Hit, direction [3]float64) [3]float64 {
	if size := vec.Length(h.Surface); size > 0 {
		return [3]float64{h.Surface[0] / size, h.Surface[1] / size, h.Surface[2] / size}
	}
	e1 := [3]float64{h.B[0] - h.A[0], h.B[1] - h.A[1], h.B[2] - h.A[2]}
	e2 := [3]float64{h.C[0] - h.A[0], h.C[1] - h.A[1], h.C[2] - h.A[2]}
	n := [3]float64{e1[1]*e2[2] - e1[2]*e2[1], e1[2]*e2[0] - e1[0]*e2[2], e1[0]*e2[1] - e1[1]*e2[0]}
	size := vec.Length(n)
	if size == 0 {
		size = 1
	}
	n = [3]float64{n[0] / size, n[1] / size, n[2] / size}
	if n[0]*direction[0]+n[1]*direction[1]+n[2]*direction[2] > 0 {
		n = [3]float64{-n[0], -n[1], -n[2]}
	}
	return n
}

// CapsuleCollision is a Collision that also answers the capsule probe's overlap and push-out (nodes.CapsuleWorld): free when
// no shape of the category is within radius of the segment a..b; PushOut moves an upright capsule standing at at (points from
// at) out of the shapes as the client's does (contacts.PushOut). Category 0: the casts' own.
type CapsuleCollision interface {
	Collision
	CapsuleFree(a, b [3]float64, radius float64, category int) bool
	PushOut(at, a, b [3]float64, radius float64, category int) ([3]float64, bool)
}
