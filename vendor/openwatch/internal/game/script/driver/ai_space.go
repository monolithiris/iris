// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// How the units of a wave keep out of each other's way. A controller reserves the place it is bound for in a channel
// of the AI spatial registry (STUStatescriptStateSpatialRegistryReservation) and a path goal keeps a destination out of what others
// reserved (STUStatescriptStatePathGoal_SpatialRegistry, both in 0xD8F). On the way there the move mutators bend the walk
// (STUStatescriptStateMoveMutator*, 0xD80 and 0xD8D).
const (
	reservationClass = "STUStatescriptStateSpatialRegistryReservation"
	spatialGoalClass = "STUStatescriptStatePathGoal_SpatialRegistry"
	separationClass  = "STUStatescriptStateMoveMutatorBoidSeparation"
	sineWaveClass    = "STUStatescriptStateMoveMutatorSineWave"
	avoidEdgesClass  = "STUStatescriptStateMoveMutatorAvoidEdges"
	formationClass   = "STUStatescriptStateMoveMutatorFormation"
	mirrorClass      = "STUStatescriptStateMoveMutatorMirrorTarget"

	fieldChannel  = "m_channel"
	fieldShape    = "m_shape"            // m_shape
	fieldFitShape = "m_optionalFitShape" // m_optionalFitShape
	fieldMaxPref  = "m_maxPreference"
	fieldOwner    = "m_ownerEntity"          // m_ownerEntity
	fieldIgnore   = "m_optionalIgnoreEntity" // m_optionalIgnoreEntity
	fieldOutside  = "m_preferOutside"        // m_preferOutside
	fieldReject   = "m_rejectUnpreferred"    // m_rejectUnpreferred
)

// Reservation is a sphere of the spatial registry a controller holds.
type Reservation struct {
	Channel int
	Owner   uint32
	At      expr.Vec3
	Radius  float64
}

// Reservations are the spheres the states that are on hold now; a state whose place is not known yet holds none.
func (e *AIEngine) Reservations() []Reservation {
	var out []Reservation
	for _, k := range e.order {
		s := e.on[k]
		if s.Class != reservationClass {
			continue
		}
		if at, placed := s.ReadIn(fieldShape, "m_position").(expr.Vec3); placed {
			out = append(out, Reservation{
				Channel: expr.Int(s.Read(fieldChannel, 0, nil)), Owner: expr.ToEntity(s.Read(fieldOwner, 0, nil)),
				At: at, Radius: expr.Float(s.ReadIn(fieldShape, "m_radius")),
			})
		}
	}
	return out
}

// SpatialGoal is a path goal over one channel of the registry. FitRadius is the sphere that has to fit at the place, Ignore the owner
// whose reservations do not count, MaxPref what the preferred side earns; Reject refuses the other side.
type SpatialGoal struct {
	Channel       int
	Ignore        uint32
	FitRadius     float64
	MaxPref       float64
	PreferOutside bool
	Reject        bool
}

// SpatialGoals are the registry's path goals that are on.
func (e *AIEngine) SpatialGoals() []SpatialGoal {
	var out []SpatialGoal
	for _, k := range e.order {
		s := e.on[k]
		if s.Class != spatialGoalClass {
			continue
		}
		out = append(out, SpatialGoal{
			Channel: expr.Int(s.Read(fieldChannel, 0, nil)), Ignore: expr.ToEntity(s.Read(fieldIgnore, 0, nil)),
			FitRadius: expr.Float(s.ReadIn(fieldFitShape, "m_radius")), MaxPref: expr.Float(s.Read(fieldMaxPref, 0, nil)),
			PreferOutside: expr.Truthy(s.Read(fieldOutside, 0, nil)), Reject: expr.Truthy(s.Read(fieldReject, 0, nil)),
		})
	}
	return out
}

// MoveMutators are the bends the states that are on ask of a walk, the client's own update functions read: separation (reach
// m_maxDistanceToNeighbors and m_weight) and the sine
// and the edge mutator. Two graphs can ask for the same bend (a Detonator runs 0xD80 and 0xD8D, with equal
// values but for the sine, which 0xD80 leaves at 0): the strongest counts, once; the edge mutator's latest.
type MoveMutators struct {
	SeparationReach, SeparationWeight       float64
	SineAmplitude, SineFrequency, SinePhase float64
	Edges                                   EdgeAvoidance
	Formation                               Formation
	Mirror                                  Mirror
}

// Mirror is STUStatescriptStateMoveMutatorMirrorTarget as its object holds it (setter, filled by; the console
// build's): the entity m_target whose movement it copies, the factor m_scale and the seconds m_delay it looks back.
// On: a state is on.
type Mirror struct {
	On           bool
	Target       uint32
	Scale, Delay float32
}

// Formation is STUStatescriptStateMoveMutatorFormation as its object holds it (setter to +0x18, filled by; the
// 's): the leader m_leader (+0x110, an entity; none unset) and the distance m_ignoreBeyondDistance (+0x108,
// 0 unset) beyond which it does nothing. On: a state is on.
type Formation struct {
	On     bool
	Leader uint32
	Within float32
}

// EdgeAvoidance is STUStatescriptStateMoveMutatorAvoidEdges as its object holds it (setter to +0x18 +0x28, filled by
// ; the 's): Lookahead m_lookaheadDistance (+0x108, 2 unset), Width m_width (+0x110, 2 unset),
// Weight m_weight (+0x118, 0 unset), Period the seconds between its casts by m_updateRate (+0x128: 0.016666668, 0.05, 0.1,
// 0.2, 0.5 for VERY_FAST to VERY_SLOW, 0.2 for any other) and Moved m_updateBotPositionDiff (+0x120, 1 unset), the
// squared distance the pawn moves that casts again at once. On: a state is on.
type EdgeAvoidance struct {
	On                                      bool
	Lookahead, Width, Weight, Period, Moved float32
}

// edgeAvoidance reads an edge mutator state as the fill does.
func edgeAvoidance(s nodes.AIState) EdgeAvoidance {
	c := clientconst.Default()
	number := func(field, unset string) float32 {
		if v := s.Read(field, 0, nil); v != nil {
			return float32(expr.Float(v))
		}
		return float32(c.Number(unset))
	}
	periods := [...]string{"ai.avoid_edges.period_very_fast", "ai.avoid_edges.period_fast", "ai.avoid_edges.period_medium",
		"ai.avoid_edges.period_slow", "ai.avoid_edges.period_very_slow"}
	period := float32(c.Number("ai.avoid_edges.period_slow"))
	if rate := expr.Int(s.Read("m_updateRate", 0, nil)); rate >= 0 && rate < len(periods) {
		period = float32(c.Number(periods[rate]))
	}
	return EdgeAvoidance{
		On:        true,
		Lookahead: number("m_lookaheadDistance", "ai.avoid_edges.lookahead_default"),
		Width:     number("m_width", "ai.avoid_edges.width_default"),
		Weight:    number("m_weight", "ai.avoid_edges.weight_default"),
		Period:    period,
		Moved:     number("m_updateBotPositionDiff", "ai.avoid_edges.moved_default"),
	}
}

// MoveMutators reads the bends that are on.
func (e *AIEngine) MoveMutators() MoveMutators {
	var m MoveMutators
	for _, k := range e.order {
		s := e.on[k]
		number := func(field string) float64 { return expr.Float(s.Read(field, 0, nil)) }
		switch s.Class {
		case separationClass:
			m.SeparationReach = max(m.SeparationReach, number("m_maxDistanceToNeighbors"))
			m.SeparationWeight = max(m.SeparationWeight, number("m_weight"))
		case avoidEdgesClass:
			m.Edges = edgeAvoidance(s)
		case mirrorClass:
			m.Mirror = Mirror{On: true, Target: expr.ToEntity(s.Read("m_target", 0, nil)), Scale: float32(number("m_scale")), Delay: float32(number("m_delay"))}
		case formationClass:
			m.Formation = Formation{On: true, Leader: expr.ToEntity(s.Read("m_leader", 0, nil)), Within: float32(number("m_ignoreBeyondDistance"))}
		case sineWaveClass:
			amplitude := number("m_amplitude")
			if math.Abs(amplitude) >= math.Abs(m.SineAmplitude) {
				m.SineAmplitude, m.SineFrequency = amplitude, number("m_frequency")
				// The request builder at C81FC3 multiplies m_phaseDegrees
				// by the float at 260FC98 before BF5160 reads it.
				m.SinePhase = float64(float32(number("m_phaseDegrees")) * float32(math.Pi/180))
			}
		}
	}
	return m
}
