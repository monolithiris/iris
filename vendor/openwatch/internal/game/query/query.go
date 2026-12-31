// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package query is the target search of a TrackTargets state, the entity filters it applies, and the world's answers to
// the config vars that ask about an entity: where it is, where it looks, which body it belongs to, its team, whether it passes a filter,
// and whether a point lies in its volume (volume.go: only of a world that has volumes).
//
// The search reads the client's TrackTargets config (scan 0xcae3b0, registration 0x1516620): m_lineOfSightRequired +0x21a,
// m_maxNumberOfTargets +0x1c0, m_sortTargetsBy +0x210, m_sortTargetsRule +0x1e8. The other fields, and the filter's m_acceptBitmask as
// flags of an entity, are read as Gamayun reads them, unverified where marked: the client's search calls obfuscated code. The rays and the
// point of the sight test are the client's (0xca3570), evaluated for each candidate as runtime.EntityParam.
//
// What lasts from one scan to the next is the node's (nodes.trackTargets): m_delayBeforeRemoval, m_updateRate, and
// m_allowTargetsToBeRemoved (+0x21d), which has the members tested anew.
package query

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// The native config var classes (STU_<hash>) answered here.
const (
	positionClass = "STUConfigVarGetEntityPosition" // an entity's position, its feet (evaluator client routine)
	// eyeClass is where its aim starts (client routine; unverified: the eye, as TrackTargets uses it).
	eyeClass = "STUConfigVarGetEntityHeadPos"
	// yawClass is its aim's yaw in degrees (client routine gives a float; unverified: the yaw).
	yawClass = "STUConfigVarGetEntityYaw"
	// turnClass is the yaw of its transform in degrees, in (-180, 180] (0xCD4990: atan2f of the level forward axis times
	// 57.29578 at 0xCD4CAE).
	turnClass = "STUConfigVarGetEntityVisualYawInDegrees"
	// pitchClass is its aim's pitch in degrees, down positive (unverified: TrackTargets negates it).
	pitchClass = "STUConfigVarGetEntityPitch"
	// movePitchClass is its movement state's pitch in degrees, down positive (expr.MovePitchClass, 0xcdba20).
	movePitchClass = expr.MovePitchClass
	// upClass is STUConfigVarGetEntityUpVector, row 1 of its transform (0xcee410 -> 0xd1b5e0): level whatever the aim (driver.bodyPoseNative).
	upClass = "STUConfigVarGetEntityUpVector"
	// facingClass is STUConfigVarGetEntityForwardVector, row 2 of its transform (0xccdd80 -> 0xd1b5e0): the level way its yaw faces.
	facingClass = "STUConfigVarGetEntityForwardVector"
	// groundClass is STUConfigVarGetEntityBasePosition, its body position (0xCE6430 -> 0xD16460): for an entity with the character mover (component
	// 31) Mover_BodyPosition 0xC371D0, the feet plus the up row times Mover_BodyOffset 0xBBF060 (Facts.Lift); for any other
	// its component 1 translation, the place.
	groundClass = "STUConfigVarGetEntityBasePosition"
	masterClass = "STUConfigVarGetHeroResponsible"    // the body it belongs to: a made entity's pet master (unverified)
	scaleClass  = "STUConfigVarGetEntityScale"        // its scale (the graphs multiply sizes by it): always 1 here
	passesClass = "STUConfigVarGetEntityPassesFilter" // whether an entity passes an entity filter
	// teamClass is the team of m_target, NoTeam for none (0xceedc0). For the bodies driver.Entities.Team has answered it already, out of the
	// filter word: here it is for a world that is asked by Native alone, such as a map object's.
	teamClass = expr.TeamClass
)

// Candidate is the parameter a filter's condition reads the entity it tests from (param(8) in the data).
const Candidate = runtime.CandidateParam

// NoTeam is the team of an entity without a team of its own.
const NoTeam = -1

// s16Turn is the commands' angle unit: a full turn is 65536.
const s16Turn = 65536

// Facts is what the world knows of an entity.
type Facts struct {
	Entity   uint32
	Position [3]float64 // its feet
	Yaw      float64    // its aim, in the commands' s16 units
	Pitch    float64    // s16 units, down positive
	Eye      float64    // m from the feet to the eye
	Height   float64    // m
	Radius   float64    // m
	Team     int        // NoTeam: none of its own
	Hero     bool       // a hero body: a player's or a training bot
	// Lift is how far its body position stands over its feet (Mover_BodyOffset 0xBBF060: the stance's pogo times min(scale, 1)
	// plus the spring's travel, mover.Mover.BodyLift); 0 for an entity without a character mover.
	Lift float64
	// Shape is where the base of its candidate shape (the capsule of Height and Radius) stands from its place: 0 for a body; for a
	// made entity without a character mover its model's bounding sphere's base (the TrackTargets candidate record 0xDB1AA0: the
	// sphere's centre less its radius in y). Its place (Position) stays the transform's, which its own searches start from.
	Shape [3]float64
	// Word is its filter word (component 26: its team bit and its kind bits) the entity filters' masks test; 0: not
	// known, and the filters read its Hero and Team as before, unless WordKnown says the client holds 0 too.
	Word uint64
	// WordKnown says Word is the client's word even when it is 0: a made entity's (its component 26 as its create gives
	// it, entities.Entity.FilterWord; the client builds no kind bits of its own), a map object's and a map point's (none),
	// whose masks are then tested on 0 as the client's filter test 0xd0da20 tests them (p110_mm: a training bot's shot, word
	// 0, passed Guardian Angel's search), and an asker's, whose team Entity_IsHostile reads (p110_word).
	WordKnown bool
	// Ungated says the client builds the entity without component 97 (clientcomp.FilterGate): every filter with a mask set but
	// any kind refuses it (driver.FilterTest.Ungated, 0xd0dbee): a map point whose definition makes none. An entity the server
	// creates never is (clientcomp.Created: the create reader adds 22, and so 97, to each).
	Ungated bool
	// Marker is a placed entity of the map that runs nothing (Markers): a search finds it only by a target tag its filter names
	// (from main).
	Marker bool
	// Tags are all of its target tags, from its placement and from what the graphs hold on it at this moment; nil: they are not known in
	// full, and a filter's tag lists do not refuse it (a body's are known: its definition's and the held ones, fx16).
	Tags []uint64
	// Phased is its own statescript phased out (a Phase Out state or IsPhased #530, nodes.PhasedOut): an enemy's search leaves
	// it out (search); PhasedFromAllies (a type 1 Phase Out) an ally's search too.
	Phased, PhasedFromAllies bool
}

// eyePosition is where the entity's aim starts.
func (f Facts) eyePosition() [3]float64 {
	return [3]float64{f.Position[0], f.Position[1] + f.Eye, f.Position[2]}
}

// segment is the capsule's segment: from the feet to the top, a radius in from both ends.
func (f Facts) segment() ([3]float64, [3]float64) {
	base := f.base()
	x, y, z := base[0], base[1], base[2]
	return [3]float64{x, y + f.Radius, z}, [3]float64{x, y + larger(f.Radius, f.Height-f.Radius), z}
}

// base is the base of its candidate shape: its place moved by Shape.
func (f Facts) base() [3]float64 {
	return [3]float64{f.Position[0] + f.Shape[0], f.Position[1] + f.Shape[1], f.Position[2] + f.Shape[2]}
}

// World is the match as the search sees it.
type World interface {
	// Facts is what the world knows of an entity: a body (or the player entity that plays it), a training bot or a made
	// entity; false for any other.
	Facts(entity uint32) (Facts, bool)
	// OwnerEntity is the body an entity belongs to: itself for a body, its pet master for a made entity.
	OwnerEntity(entity uint32) uint32
	// FreeForAll reports a free-for-all mode.
	FreeForAll() bool
	// Candidates are every entity a target search may find: the living bodies, bots and made entities.
	Candidates() []Facts
	// Clear reports whether nothing of the map's collision a sight ray's filter meets lies between its two points (true
	// while it loads).
	Clear(r SightRay) bool
}

// Markers is a world that has placed entities a search finds only by the target tags its filter names (a map's markers: the
// tutorial's highlighted areas 0x2A6 and 0x2DF, which the player's 0xB40 TrackTargets n95 looks for within 5 m; from main).
type Markers interface {
	MarkersTagged(tags []uint64) []Facts
}

// SightRay is one ray of a sight test: from a point to another, cast with the filter asset the search's m_lineOfSightFilter names (0:
// none, and the world casts with the client's default, expr.Names.SightFilter), by the searching entity (Caster) for a
// candidate (Target), which the ray does not count as in its way.
type SightRay struct {
	From, To       [3]float64
	Filter         uint64
	Caster, Target uint32
	// Tags are the tag lists of the search's ray filter m_lineOfSightFilter (any of, all of, none of): an entity whose tags the lists
	// refuse is not met by the ray. Mei's Blizzard 0x065E n2 lists none of 0x3A (the barriers: Reinhardt's 0x11A, the dome 0x1C3,
	// Brigitte's 0x2284, Sigma's 0x2D25), 0x2A0, 0x2CB (Ice Wall 0x932) and 0x385 (Cryo-Freeze 0x90B), so its storm reaches
	// through them.
	Tags [3][]uint64
}

// Asker is the statescript instance that asks.
type Asker interface {
	// Entity is the instance's own entity.
	Entity() uint32
	// Evaluate is the value of a config var.
	Evaluate(cfg any) expr.Value
	// EvaluateRef is a config var read as a reference (client slot 5): a list stays the whole list.
	EvaluateRef(cfg any) expr.Value
	// EvaluateFor is the value of a config var with the parameter Candidate set to an entity.
	EvaluateFor(cfg any, candidate uint32) expr.Value
	// EvaluateForTarget is the value of a config var with runtime.EntityParam set to an entity, as the search reads what it evaluates for
	// each candidate: the sight point and the rays.
	EvaluateForTarget(cfg any, candidate uint32) expr.Value
}

// Native is the value of a native config var; false for a class it does not answer.
func Native(w World, cfg expr.Config, a Asker) (expr.Value, bool) {
	class, _ := cfg["$"].(string)
	switch class {
	case insideClass:
		return inside(w, cfg, a)
	case teamClass:
		entity := expr.ToEntity(a.Evaluate(cfg["m_target"]))
		if expr.NoEntity(entity) {
			return NoTeam, true
		}
		if f, known := w.Facts(entity); known {
			return f.Team, true
		}
		return nil, false
	case positionClass, eyeClass, yawClass, turnClass, pitchClass, movePitchClass, upClass, facingClass, groundClass, scaleClass,
		passesClass, masterClass:
	default:
		return nil, false
	}
	entity, ok := entityOf(cfg, a)
	if class == masterClass {
		if !ok {
			return nil, true
		}
		return expr.Entity{ID: w.OwnerEntity(entity)}, true
	}
	var facts Facts
	if ok {
		facts, ok = w.Facts(entity)
	}
	if class == passesClass {
		return ok && Passes(w, data.Obj(cfg["m_filter"]), facts, a), true
	}
	if !ok {
		return nil, true
	}
	return answer(class, facts), true
}

// entityOf is the entity a native config var names in m_entity; false when it names no valid entity. An unset m_entity is
// the null id, not the asking entity: the stock evaluators look it up and fail (expr.NoEntityAnswer; dq16).
func entityOf(cfg expr.Config, a Asker) (uint32, bool) {
	field := cfg["m_entity"]
	if field == nil {
		return expr.InvalidEntity, false
	}
	found := expr.ToEntity(a.Evaluate(field))
	return found, expr.ValidEntity(found)
}

// answer is a native config var's value for a known entity.
func answer(class string, f Facts) expr.Value {
	switch class {
	case positionClass:
		return vecValue(f.Position)
	case groundClass:
		return vecValue([3]float64{f.Position[0], expr.F32(f.Position[1] + f.Lift), f.Position[2]})
	case eyeClass:
		return vecValue(f.eyePosition())
	case yawClass:
		return expr.F32(f.Yaw * 360.0 / s16Turn)
	case turnClass:
		return expr.F32(turnDegrees(f.Yaw))
	case pitchClass, movePitchClass:
		return expr.F32(f.Pitch * 360.0 / s16Turn)
	case upClass, facingClass:
		if class == upClass {
			return expr.Vec3{Y: 1}
		}
		sin, cos := math.Sincos(f.Yaw * 2 * math.Pi / s16Turn)
		return expr.Vec3{X: expr.F32(sin), Z: expr.F32(cos)}
	}
	return 1.0 // scaleClass
}

// vecValue is a vector as a statescript Vec3, each part rounded to float32.
func vecValue(v [3]float64) expr.Value {
	return expr.Vec3{X: expr.F32(v[0]), Y: expr.F32(v[1]), Z: expr.F32(v[2])}
}

// turnDegrees is a yaw in s16 turn units as the degrees atan2f gives, in (-180, 180].
func turnDegrees(yaw float64) float64 {
	d := math.Mod(yaw*360.0/s16Turn, 360)
	if d > 180 {
		d -= 360
	} else if d <= -180 {
		d += 360
	}
	return d
}
