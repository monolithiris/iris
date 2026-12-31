// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package placement

// Scene is what the queries are cast in. The client's queries run with the flag at +0x19a set: a shape that already touches at the start
// is a hit at fraction 0. An implementation with nothing but the map answers for its static geometry and reads no Cast.Ignore; other
// entities come in when they become query targets.
type Scene interface {
	// Ray is the nearest thing on the segment from Start to End; Radius is not read.
	Ray(c Cast) (Hit, bool)
	// Sphere is the nearest thing a sphere of Radius meets on its way from Start to End.
	Sphere(c Cast) (Hit, bool)
	// Capsule says whether the capsule between Start and End, Radius thick, touches anything.
	Capsule(c Cast) bool
}

// StepSweeper is a Scene that can also sweep a sphere with the map objects that carry no one where a player's client poses them
// for its own predicted step (the view's contact with such an object, aimFinder.onObject); Hit.Object says it met one of them.
type StepSweeper interface {
	SteppedSphere(c Cast) (Hit, bool)
}

// FaceProber is a Scene that lists the map's faces near a point (the placement aim's floor test, aimFinder.isFloor); ok is
// false when it cannot.
type FaceProber interface {
	FacesNear(at Vec, radius float32) ([]Face, bool)
}

// Face is a triangle near a point: its face normal's y (by its winding) and whether its surface is one the probe does not
// stand on.
type Face struct {
	UpY         float64
	NotWalkable bool
	Distance2   float64 // the squared distance from the point to the triangle's nearest point
}

// Cast is one query of a Scene.
type Cast struct {
	Start, End Vec
	Radius     float32
	// Segment, when not zero, is the axis of the capsule that is swept in place of a sphere.
	Segment Vec
	Filter  Filter
	// Ignore are the entities the query passes through: the state's own and those of its list.
	Ignore []uint32
	// PassProps passes the shapes of the standing breakable props (contacts.StaticShape.Breakable).
	PassProps bool
	// PassUnscened passes those of them that are not of the scene category (contacts.StaticShape.Unscened).
	PassUnscened bool
}

// Filter says what a query meets: a filter asset by its GUID (0: none), or, with ByTeam, the filter the client's code builds for a pawn of
// the team (0xbcaa70).
//
// HYPOTHESIS: what the assets let through is not read from the install, and the map counts as one set for all of them. Refuted when client
// and server disagree on a placement near props that the assets' bits would tell apart.
type Filter struct {
	Asset  uint64
	ByTeam bool
	Team   int
}

// Hit is what a query met.
type Hit struct {
	Point, Normal Vec
	Fraction      float32 // how far along: 0 at Start, 1 at End
	Entity        uint32  // 0: the map
	NotWalkable   bool    // the triangle's surface bit for no ground (bit 0 of the client's result flags)
	Object        bool    // a sphere met a map object that carries no one (not the map, nor a carrier)
}

// SightState says what the search's line of sight goes to.
type SightState int

const (
	NoSight      SightState = iota // none is asked for: passes
	MissingSight                   // the entity it names does not exist: fails
	SeenEntity                     // to an entity, at Sight.Target
)

// Sight is the line of sight a Query asks for, as the world fills it in.
type Sight struct {
	State  SightState
	Entity uint32
	Team   int // for the second line's filter (Query.Fallback)
	// Target is the hard point's place in the world. The client takes it from the animated model, where a server may use a stand-in
	// (HYPOTHESIS: that matters only for a line that grazes geometry).
	Target Vec
}
