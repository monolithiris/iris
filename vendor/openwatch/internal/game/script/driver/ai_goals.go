// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// The path goals a move desire scores a destination by beyond the envelopes and the line of sight (PathGoals), with the fields
// gives them: StatePathGoal_Random's m_minPreference and m_maxPreference, StatePathGoal_DistanceTraveled's
// m_distBeyondForNoPreference, m_distWithinForMaxPreference and m_rejectIfNoPreference, and StatePathGoal_PreferZone's m_preference,
// m_pointOnPlane and m_planeNormal.
const (
	pathRandomClass    = "STUStatescriptStatePathGoal_Random"
	pathTraveledClass  = "STUStatescriptStatePathGoal_DistanceTraveled"
	pathPreferZone     = "STUStatescriptStatePathGoal_PreferZone"
	fieldMinPreference = "m_minPreference"
	fieldMaxPreference = "m_maxPreference"
	traveledBeyond     = "m_distBeyondForNoPreference"
	traveledWithin     = "m_distWithinForMaxPreference"
	traveledReject     = "m_rejectIfNoPreference"
)

// RandomGoal is a StatePathGoal_Random that is on: each destination scores a draw between Min and Max.
type RandomGoal struct{ Min, Max float64 }

// TraveledGoal is a StatePathGoal_DistanceTraveled that is on: the score falls from MaxPreference at Within metres of travel to
// MinPreference at Beyond; a destination at Beyond or further is refused when Reject says so.
type TraveledGoal struct {
	Beyond, Within, MinPreference, MaxPreference float64
	Reject                                       bool
}

// ZoneGoal is a StatePathGoal_PreferZone that is on: a destination on the side of the plane through Point that Normal points to
// earns Preference; with Reject (m_rejectOutside) one outside is refused. The plane's normal is laid flat when
// m_forcePlaneNormalToXZ says so (its y dropped, the rest normalized), and ExtraCone (m_extraOutsideConeAngleDegrees) widens the
// zone past the plane: a destination counts when the way to it from Point is within 90 + ExtraCone / 2 degrees of the normal. The
// class has no client code: the cone's reading is INFERRED from the field's name (0x0D8F n43: flat, 110, 10).
type ZoneGoal struct {
	Preference    float64
	Point, Normal expr.Vec3
	Reject        bool
	ExtraCone     float64
}

// Holds reports whether a destination is in the zone.
func (z ZoneGoal) Holds(p [3]float64) bool {
	d := [3]float64{p[0] - z.Point.X, p[1] - z.Point.Y, p[2] - z.Point.Z}
	along := d[0]*z.Normal.X + d[1]*z.Normal.Y + d[2]*z.Normal.Z
	if z.ExtraCone <= 0 {
		return along > 0
	}
	length := math.Sqrt(d[0]*d[0]+d[1]*d[1]+d[2]*d[2]) * math.Sqrt(z.Normal.X*z.Normal.X+z.Normal.Y*z.Normal.Y+z.Normal.Z*z.Normal.Z)
	if length == 0 {
		return true
	}
	half := math.Min(180, 90+z.ExtraCone/2) * math.Pi / 180
	return along/length >= math.Cos(half)
}

// pathTacticalVolume is StatePathGoal_TacticalVolume {m_volumeID, m_volumeList, m_rejectUnpreferred, m_goalNotAllowedToChangeSampleFrequency}
// under StatePathGoal_Preference (m_minPreference, m_maxPreference). Every instance in the data rejects the unpreferred with a
// preference of 1 (0x0C0E n13 / n31, the stakeout volume #7547; 0x0D8F n92 / n93 the global list #17370; 0x0FF3 n4): a destination
// must lie in the volume, or one of the list.
const pathTacticalVolume = "STUStatescriptStatePathGoal_TacticalVolume"

// VolumeGoal is a StatePathGoal_TacticalVolume that is on: a destination whose tactical volume is one of Volumes earns MaxPreference,
// another MinPreference, or is refused when Reject says so. The class has no client code: reading the inputs so is
// INFERRED from the field names.
type VolumeGoal struct {
	Volumes                      []int
	MinPreference, MaxPreference float64
	Reject                       bool
}

// VolumeGoals are the tactical volume goals that are on.
func (e *AIEngine) VolumeGoals() []VolumeGoal {
	var out []VolumeGoal
	for _, s := range e.StatesOf(map[string]bool{pathTacticalVolume: true}) {
		goal := VolumeGoal{MinPreference: expr.Float(s.Read(fieldMinPreference, 0, nil)), MaxPreference: expr.Float(s.Read(fieldMaxPreference, 0, nil)),
			Reject: expr.Truthy(s.Read("m_rejectUnpreferred", 0, nil))}
		for _, field := range []string{"m_volumeID", "m_volumeList"} {
			switch v := s.Read(field, 0, nil).(type) {
			case nil:
			case expr.Array:
				for _, id := range v {
					goal.Volumes = append(goal.Volumes, expr.Int(id))
				}
			default:
				goal.Volumes = append(goal.Volumes, expr.Int(v))
			}
		}
		out = append(out, goal)
	}
	return out
}

// SightGoal is a StatePathGoal_LOS that is on, beyond its m_maxPreference (driver.AIEngine.PathGoals): the place it wants a line to
// (m_lineOfSightPoint: a point, or nil for the move's target), the offset of the eye from a destination's ground (m_eyeOffset, nil
// for none), the furthest a line counts (m_maxDistance, 0 for no limit) and whether a destination with no line is refused
// (m_rejectFailure). The class has no client code: reading the fields so is INFERRED. m_requiresLOS alone refuses
// nothing: ten goals of the data (0x06FE n11) keep it on and turn m_rejectFailure off after three failed searches (#6780 < 3). The
// data's: 0x06FE n22, 0x0B36, 0x0BD0, 0x0C0E n28 (eye offsets 0.4 to 1.5 up, 50 or 200 m, refused); 0x0DFB n14 / n26, 0x0D1C n102
// (not refused).
type SightGoal struct {
	Point       expr.Value
	Eye         *expr.Vec3
	MaxDistance float64
	Reject      bool
}

// SightGoals are the line of sight goals that are on.
func (e *AIEngine) SightGoals() []SightGoal {
	var out []SightGoal
	for _, s := range e.StatesOf(map[string]bool{pathLOSClass: true}) {
		goal := SightGoal{Point: s.Read("m_lineOfSightPoint", 0, nil), MaxDistance: expr.Float(s.Read("m_maxDistance", 0, nil)),
			Reject: expr.Truthy(s.Read("m_rejectFailure", 0, nil))}
		if eye, ok := s.Read("m_eyeOffset", 0, nil).(expr.Vec3); ok {
			goal.Eye = &eye
		}
		out = append(out, goal)
	}
	return out
}

// accuracyModClass is STUStatescriptStateAIAccuracyMod: the fields gives m_forWeaponID, m_coneAngleDegrees and
// m_applyToAllWeapons.
const (
	accuracyModClass = "STUStatescriptStateAIAccuracyMod"
	accuracyWeapon   = "forWeaponID"
	accuracyCone     = "coneAngleDegrees"
	accuracyAll      = "applyToAllWeapons"
)

// AccuracyCone is the cone, in degrees, an accuracy mod that is on gives a weapon (an identifier): the latest one that names it or
// every weapon; false when none does.
func (e *AIEngine) AccuracyCone(weapon uint64) (float64, bool) {
	for i := len(e.order) - 1; i >= 0; i-- {
		s := e.on[e.order[i]]
		if s.Class != accuracyModClass {
			continue
		}
		id, named := s.Fields[accuracyWeapon].(expr.Asset)
		if expr.Truthy(s.Fields[accuracyAll]) || named && id.GUID == weapon {
			return expr.Float(s.Fields[accuracyCone]), true
		}
	}
	return 0, false
}

// noAirborneFireClass is STUStatescriptStateDoNotFireWhileAirborne (0xD7C n21, 0xD9F n28).
const noAirborneFireClass = "STUStatescriptStateDoNotFireWhileAirborne"

// HoldsFireWhileAirborne reports whether a state that is on keeps the fire control released while the pawn is in the air.
func (e *AIEngine) HoldsFireWhileAirborne() bool {
	return len(e.StatesOf(map[string]bool{noAirborneFireClass: true})) > 0
}

// ignoreObstaclesClass is STUStatescriptStateAIIgnoreStaticObstacles (0xD8D n14, the Detonator's run at the payload).
const ignoreObstaclesClass = "STUStatescriptStateAIIgnoreStaticObstacles"

// IgnoresStaticObstacles reports whether a state that is on has the pawn's way go through the objects standing on the walkable set.
func (e *AIEngine) IgnoresStaticObstacles() bool {
	return len(e.StatesOf(map[string]bool{ignoreObstaclesClass: true})) > 0
}

// PathScorers are the goals of those three classes that are on.
func (e *AIEngine) PathScorers() (random []RandomGoal, traveled []TraveledGoal, zones []ZoneGoal) {
	for _, s := range e.StatesOf(map[string]bool{pathRandomClass: true, pathTraveledClass: true, pathPreferZone: true}) {
		number := func(field string) float64 { return expr.Float(s.Read(field, 0, nil)) }
		switch s.Class {
		case pathRandomClass:
			random = append(random, RandomGoal{Min: number(fieldMinPreference), Max: number(fieldMaxPreference)})
		case pathTraveledClass:
			traveled = append(traveled, traveledGoal(s, number))
		case pathPreferZone:
			if zone, ok := preferZone(s, number); ok {
				zones = append(zones, zone)
			}
		}
	}
	return random, traveled, zones
}

func traveledGoal(s nodes.AIState, number func(string) float64) TraveledGoal {
	return TraveledGoal{Beyond: number(traveledBeyond), Within: number(traveledWithin), MinPreference: number(fieldMinPreference),
		MaxPreference: number(fieldMaxPreference), Reject: expr.Truthy(s.Read(traveledReject, 0, nil))}
}

// preferZone reads a prefer-zone goal; false while its plane does not evaluate to two vectors (the entity it is measured from is gone).
func preferZone(s nodes.AIState, number func(string) float64) (ZoneGoal, bool) {
	point, placed := s.Read("m_pointOnPlane", 0, nil).(expr.Vec3)
	normal, aimed := s.Read("m_planeNormal", 0, nil).(expr.Vec3)
	if !placed || !aimed {
		return ZoneGoal{}, false
	}
	if expr.Truthy(s.Read("m_forcePlaneNormalToXZ", 0, nil)) {
		normal.Y = 0
		if l := math.Hypot(normal.X, normal.Z); l > 0 {
			normal.X, normal.Z = normal.X/l, normal.Z/l
		}
	}
	return ZoneGoal{Preference: number("m_preference"), Point: point, Normal: normal, Reject: expr.Truthy(s.Read("m_rejectOutside", 0, nil)),
		ExtraCone: number("m_extraOutsideConeAngleDegrees")}, true
}
