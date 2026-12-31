// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"

	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// The orientation states of an AI's pawn: STUStatescriptStateAIOrientationBasic and STUStatescriptStateAIOrientationMouseSimulation.
// CODE: both runtime classes share their begin and end: the begin
// evaluates m_bodyEntity, takes that entity's component 86 and builds the class's record
// through its own slot 55, stamps it with the state's id and m_priority's record (its level, 9999 with none, and its tie byte)
// and files it in the component's orientation list at +0x290; the end takes it out. The basic
// record is kind 1 with m_yawRadiansPerSecond and m_pitchRadiansPerSecond evaluated once at the begin, pi
// for an unset one; the mouse record is kind 2 and holds no number.
//
// What reads the list is server-side: the client component only initializes, inserts, removes, and clears the list.
// the same four - bounded by
// the index's coverage. So the record and its order are the client's, and the turn the server makes of the top record is
// INFERRED from the field names: the pawn's view turns toward where the AI wants it at most the yaw and pitch rates a second.
const (
	orientationBasicClass = "STUStatescriptStateAIOrientationBasic"
	orientationMouseClass = "STUStatescriptStateAIOrientationMouseSimulation"
)

// The kinds of orientation record (+8 of the record).
const (
	OrientationBasic = 1
	OrientationMouse = 2
)

// Orientation is one record of the pawn's orientation list: the state that filed it (Key), its kind, the level and tie rule
// of its priority (+12, +16) and, for a basic one, its rates in radians a second (+20 yaw, +24 pitch), float32 as the client
// keeps them.
type Orientation struct {
	Key                [3]int
	Kind               int
	Priority           float32
	Above              bool
	YawRate, PitchRate float32
}

// orientationOf is the record a state files at its begin, as the client builds it (then for the
// priority); false for a state of another class.
func orientationOf(s nodes.AIState) (Orientation, bool) {
	o := Orientation{Key: s.Key, Priority: float32(clientconst.Default().Number("ai.orientation.priority_default"))}
	switch s.Class {
	case orientationBasicClass:
		o.Kind = OrientationBasic
		unset := float32(clientconst.Default().Number("ai.orientation.rate_default"))
		o.YawRate, o.PitchRate = unset, unset
		if v, ok := s.Fields["yawRadiansPerSecond"]; ok && v != nil {
			o.YawRate = float32(expr.ToFloat(v, float64(unset)))
		}
		if v, ok := s.Fields["pitchRadiansPerSecond"]; ok && v != nil {
			o.PitchRate = float32(expr.ToFloat(v, float64(unset)))
		}
	case orientationMouseClass:
		o.Kind = OrientationMouse
	default:
		return Orientation{}, false
	}
	if p, ok := s.Fields["priority"].(expr.Priority); ok {
		o.Priority, o.Above = float32(p.Level), p.Above
	}
	return o, true
}

// orientationAt is where files a record in a list: before the first whose level is lower, or equal when the new
// record's tie byte is set; at the end when none is.
func orientationAt(list []Orientation, o Orientation) int {
	for i, held := range list {
		if o.Priority > held.Priority || (o.Above && o.Priority == held.Priority) {
			return i
		}
	}
	return len(list)
}

// orient files a state's record when it comes on and takes it out when it ends. A request again for a state that is on (its
// config changed) leaves the record as it was filed: the client evaluates the record's fields once, at the begin.
func (e *AIEngine) orient(s nodes.AIState, on bool) {
	at := -1
	for i, held := range e.orientations {
		if held.Key == s.Key {
			at = i
		}
	}
	if !on {
		if at >= 0 {
			e.orientations = append(e.orientations[:at], e.orientations[at+1:]...)
		}
		return
	}
	o, ok := orientationOf(s)
	if !ok || at >= 0 {
		return
	}
	i := orientationAt(e.orientations, o)
	e.orientations = append(e.orientations, Orientation{})
	copy(e.orientations[i+1:], e.orientations[i:])
	e.orientations[i] = o
}

// Orientation is the top record of the pawn's orientation list; false when no orientation state is on.
func (e *AIEngine) Orientation() (Orientation, bool) {
	if len(e.orientations) == 0 {
		return Orientation{}, false
	}
	return e.orientations[0], true
}

// Turn is the angle a view at from turns to toward want in dt seconds at most rate radians a second, the shorter way round:
// the server's reading of a basic record (INFERRED, see the orientation states above), in the client's float32.
func Turn(from, want, rate, dt float32) float32 {
	delta := float32(math.Remainder(float64(want-from), 2*math.Pi))
	limit := rate * dt
	delta = max(-limit, min(limit, delta))
	return float32(math.Remainder(float64(from+delta), 2*math.Pi))
}
