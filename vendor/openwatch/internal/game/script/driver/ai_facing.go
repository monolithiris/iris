// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/clientconst"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// The default facing of an AI's pawn: STUStatescriptStateDefaultAIFacing. CODE: its begin (slot 23, and
// slot 25 when its config changes:) takes the component 86 of the
// state's entity, evaluates m_chaseRate and m_faceDesiredVelocity (+0xF0,
// truthy), and writes max(0.1, rate) to the component's +0x220 and the flag to its +0x225; its end (slot 24,
// ) writes the component's own values back, 5.0 and false. No
// stack: the last begin or end stands. The is the same.
//
// No client logic reads the two fields back, apart from the setter and reset.
// constructor; bounded by the index's coverage. So what the server makes of them is INFERRED from the field names: a pawn
// whose record faces its desired velocity turns toward the way it walks, when nothing else names where it looks, at most
// the chase rate in radians a second. A record that does not (the component's own) leaves the server's facing as it was.
const defaultFacingClass = "STUStatescriptStateDefaultAIFacing"

// Facing is the component's default facing record: the chase rate (+0x220, float32 as the client keeps it) and whether the pawn
// faces its desired velocity (+0x225).
type Facing struct {
	ChaseRate    float32
	FaceVelocity bool
}

// componentFacing is the record the component holds with no DefaultAIFacing state on.
func componentFacing() Facing {
	return Facing{ChaseRate: float32(clientconst.Default().Number("ai.facing.chase_rate_default"))}
}

// FacingRecord is the default facing record of one entity's component 86, as its DefaultAIFacing states write it. The zero
// record is the component's own. A controller's engine keeps the one its graphs write (AIEngine.Request); a pawn whose own
// graphs hold the state keeps its own (the Detonator's 0x0DA4 is a graph of its body, 0x187E).
type FacingRecord struct {
	held Facing
}

// File writes a DefaultAIFacing state's record when it begins or its config changes, and the component's own when it ends;
// a state of another class writes nothing.
func (r *FacingRecord) File(s nodes.AIState, on bool) {
	if s.Class != defaultFacingClass {
		return
	}
	if !on {
		r.held = Facing{}
		return
	}
	rate := float32(0)
	if v, ok := s.Fields["chaseRate"]; ok && v != nil {
		rate = float32(expr.ToFloat(v, 0))
	}
	least := float32(clientconst.Default().Number("ai.facing.chase_rate_least"))
	r.held = Facing{ChaseRate: max(least, rate), FaceVelocity: expr.Truthy(s.Fields["faceDesiredVelocity"])}
}

// Facing is the record (the component's own while no state wrote one).
func (r *FacingRecord) Facing() Facing {
	if r.held == (Facing{}) {
		return componentFacing()
	}
	return r.held
}

// Written reports whether a state's begin wrote the record and no end has put the component's own back.
func (r *FacingRecord) Written() bool { return r.held != (Facing{}) }

// WalkFacingRate is the rate, radians a second, at which a pawn with nothing else to look at turns toward the way it walks,
// when the record faces its desired velocity (INFERRED, above); false when it does not.
func (r *FacingRecord) WalkFacingRate() (float32, bool) {
	f := r.Facing()
	return f.ChaseRate, f.FaceVelocity
}

// IsFacingClass reports whether a state class writes the default facing record.
func IsFacingClass(class string) bool { return class == defaultFacingClass }

// Facing is the default facing record the controller's graphs wrote.
func (e *AIEngine) Facing() Facing { return e.facing.Facing() }

// WalkFacingRate is FacingRecord.WalkFacingRate of the controller's record.
func (e *AIEngine) WalkFacingRate() (float32, bool) { return e.facing.WalkFacingRate() }
