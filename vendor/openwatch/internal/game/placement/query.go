// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package placement answers whether a hero's thing fits where the player points it: the client's state class
// STUStatescriptStateValidatePlacement (begin 0x8e9830, update 0x8e9a10, which calls the search 0xcb65e0). A Query holds the state's
// fields as evaluated, Compute turns it into an Answer over the map's scene, and the state then sets its graph variables from the Answer
// and fires its valid or its invalid plug. FindAim (aim.go) is the package's other question, the aim of a slam.
//
// Every number is a float32, because the client's are.
package placement

// Vec is a point or a direction: x, y (up), z.
type Vec [3]float32

// Query is a ValidatePlacement state's fields, evaluated; a field the state leaves out has the client's default.
type Query struct {
	// The cast that looks for the surface (m_initialFindCast): from Origin along Dir for Length, with Ref as the reference its sample
	// pattern is turned by. All zero when the state has no cast.
	Origin, Dir, Ref Vec
	Length           float32
	// SampleSpacing (m_initialFindCastRepeatRadius) is how far the four outer samples stand from the centre one; 0: the centre alone.
	SampleSpacing float32
	// SideSpacing (m_initialFindCastEndConeRadius) is how far along the surface each side ray's end is shifted.
	SideSpacing float32
	// Facing (m_initialFindCastValidationForward) is the axis in the surface that the side rays go by.
	Facing Vec
	// Up (m_initialFindCastValidateAgainstNormal) is what the surface's normal is held against, within SlopeDegrees
	// (m_initialFindCastValidateAgainstNormalToleranceDeg, default 10); zero: any slope will do.
	Up           Vec
	SlopeDegrees float32
	// SideDegrees (m_initialFindCastRingNormalToleranceDeg, default 10) is how far a side ray's normal may turn from the centre's.
	SideDegrees float32
	// StepHeight (m_initialCastPlaneThickness, default 0.05) is how far over the surface's plane a side ray that turned more may end.
	StepHeight float32

	// AnyFooting (m_allowNonWalkable) takes footing nobody can walk on.
	AnyFooting bool
	// The five footing spheres: their diameter (m_supportCastWidth), their distance from the middle (m_supportCastRingRadius), and how far
	// over the surface (m_supportCastStartHeightOffset, default 0.1) each starts and how far it goes down (m_supportCastLength, default 0.2).
	FootingDiameter float32
	FootingSpacing  float32
	FootingUp       float32
	FootingDown     float32
	// Snap (m_fixupToHigherCharCollision) moves the place onto what a short ray down to it meets.
	Snap bool

	// The capsule that must be free over the place (m_clearanceCheckHeight, m_clearanceCheckRadius).
	BodyHeight, BodyRadius float32

	// Fallback (m_invalidateOutOfPlayerCollision) has the second line of sight cast with the team's filter.
	Fallback bool
	// The GUIDs of the filter assets of the cast (m_initialFindCastFilter), of the footing and the body (m_castFilter) and of the first line
	// of sight (m_lineOfSightFilterOverride), 0 for none. What an asset lets through is for the world to know.
	CastFilter, QueryFilter, SightFilter uint64

	// Self is the entity whose state asks.
	Self uint32
	// Ignore (m_ignoreEntities) is the list as evaluated, without those that have no entity id.
	Ignore []uint32
	// Sight (m_validateSightToEntity) is the entity the place must see, 0 for none, and HardPoint (m_validateSightToHardpoint) the point of
	// its model.
	Sight     uint32
	HardPoint uint64

	// Preview is the state's second cast descriptor (m_clientInitialFindCast, STU +0x100, the same STUValidationCast as the first): its
	// origin, direction and length; HasPreview says the state sets it.
	HasPreview                bool
	PreviewOrigin, PreviewDir Vec
	PreviewLength             float32
}

// Answer is what the search found.
type Answer struct {
	Position Vec    // where the thing goes
	Normal   Vec    // the surface's normal there
	Tangent  Vec    // an axis in the surface
	First    Vec    // where the first sample's ray met something, or its end when it met nothing
	Entity   uint32 // whose surface it is; 0: the map's
	Valid    bool
	Hit      bool // the first sample's ray met something, or some sample was valid
}
