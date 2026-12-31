// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"math"

	"openwatch/internal/game/script/data"
)

// The evaluators of an entity's controller and of a controller's AI fire target, which the host answers through
// ControllerAsker and FireTargetAsker.

// ControllerClass (evaluator 0xcdbde0) answers with the controller, component 43, of the entity in m_controlledEntity. No controller
// gives the null entity: so does a body its player has left for another (0x26A node 2 tests for that). The class is not among
// Asker's: a state that reads it is checked again at every update only in a context with a ControllerAsker. Without one the answer is
// the entity itself, which serves the graphs, as they ask no more than whether the controller is valid.
const ControllerClass = "STUConfigVarGetEntityController"

// ControllerAsker is a context that knows entities' controllers. ControllerOf is the controller of an entity (the null
// entity for none); a nil value with true is a miss (the context knows controllers and has no entry for the entity, stock
// 0xd15520 finds nothing); false when the context knows no controllers.
type ControllerAsker interface {
	ControllerOf(entity uint32) (Value, bool)
}

// FireTargetClass is the evaluator 0xccb2b0 (tb12): the entity m_targeter names is looked up through the host (vt+0x238,
// entity slot 71), its component 70 (STUAITargetingComponent, the AI fire control of a controller) is asked for slot m_targetingID
// (0xbc7f40, null -> 0), and the entity that slot holds is the value. Sentry Turret's beam 0x1590 n7 stacks it into its
// target #536 (F7262B36(self) = the turret's controller 0x0256) before n9's TrackRay. HYPOTHESIS: the slot holds the
// target the controller's AI engine engages (the writer of comp 70 is unread); only slot 0 is held.
const FireTargetClass = "STUConfigVarGetAITarget"

// FireTargetAsker is a context that knows controllers' AI fire targets. known is false for an entity it says nothing of
// (the class then has no value); target 0 is an empty slot (the null entity).
type FireTargetAsker interface {
	FireTarget(entity uint32, slot int) (target uint32, known bool)
}

// controllerOf is ControllerClass's value: the controller of the entity m_controlledEntity gives where the context knows it; null on
// a miss (stock 0xcdbde0: 0xd15520 finds no entry -> unanswered, re-polled; not left to Native); the entity itself where the
// context knows no controllers.
func controllerOf(o Config, ctx Context) (Value, bool) {
	entity := Evaluate(o["m_controlledEntity"], ctx)
	if a, ok := ctx.(ControllerAsker); ok && asks(ctx) {
		if v, known := a.ControllerOf(ToEntity(entity)); known {
			if v == nil {
				// a miss: stock 0xcdbde0 finds no component 43 (0xd15520 al=0), answers nothing and watches the entity
				// table (0xbdba60, 0x2e); the context already polls the class, so the null value is that same unanswered
				// read without the native fallback's gap warning (an unpossessed pet, a made entity: no component 43)
				return nil, true
			}
			return v, true
		}
	}
	return entity, true
}

// fireTarget is FireTargetClass's value: the entity in slot m_targetingID of the AI fire control of the entity m_targeter names,
// the null entity when the context says the slot or entity holds nothing it knows (stock 0xccb2b0 hands the host's vt+0x238
// the null entity 0x3241288 as the default (0xccb3e2), writes the entity it gives (0xf66c80) and answers al=1 (0xccb41c),
// m_targeter unset the null entity (0xccb32c), m_targetingID unset slot 0 (0xccb325)); no answer from a context that knows no
// fire targets.
func fireTarget(o Config, ctx Context) (Value, bool) {
	a, ok := ctx.(FireTargetAsker)
	if !ok {
		return nil, false
	}
	entity := ToEntity(Evaluate(o["m_targeter"], ctx))
	if target, known := a.FireTarget(entity, int(Int(Evaluate(o["m_targetingID"], ctx)))); known {
		return Entity{ID: target}, true
	}
	return Entity{}, true
}

// The per-target records of a controller's AI fire control (component 70, STUAITargetingComponent): {m_target (m_target, +0x10),
// m_perceiver (+0x18)}, both evaluated as entities (unset: the null id 0x3241288). CODE: the world lookup (vt+0x60 ->
// vt+0x168) of m_perceiver failing, or the entity having no component 70 (0xbc87e0: word 1 bit 6), gives no value; else
// the table at component 70 +0x98 is asked for m_target's record (0xbc6a70: a map keyed by the entity id, node +0x18) and a
// float of the record is the answer (0xf66d00). The records' writer is not in the client (no caller of an insert into
// +0x98 and no writer of +0x110/+0x114 was found; 0xbc6a70's other callers 0xbc7530 and 0xcf2810 only read), so what the
// floats hold is unread: the server answers only the no-record branch and leaves a held record to Native.
const (
	// AIRecordFloatClass is STUConfigVarAITargetNotVisibleTime (CODE 0xcedd90): the record's +0x110; no record: 3.4028235e38 (FLT_MAX,
	// 0x2610804), answered (PROVEN). The hero bots' order gate 0x456 n85 asks it "> 2" of the engaged target.
	AIRecordFloatClass = "STUConfigVarAITargetNotVisibleTime"
	// AIRecordFloat2Class is STUConfigVarAITargetVisibleTime (CODE 0xce7ea0): the record's +0x114; no record: no value (0xce821f, PROVEN).
	AIRecordFloat2Class = "STUConfigVarAITargetVisibleTime"
)

// AIRecordAsker is a context that knows the targets a controller's AI fire control holds records of. known is false for
// an entity it says nothing of (no component 70 the context knows: the classes then have no value); held is whether the
// control has a record of the target, or of any target for target 0.
type AIRecordAsker interface {
	AIRecord(controller, target uint32) (held, known bool)
}

// AITargetRecord is one record of a controller's per-target table (component 70 +0x98) as the server keeps it: the fields the
// client's evaluators read of a record, each by its offset. The client reads them and has no writer of them (above), so what
// the server writes is its own: INFERRED from the names of the classes that read them (driver.AIEngine.Perceive).
type AITargetRecord struct {
	Entity   uint32 // +0x18
	Position Vec3   // +0x50, where the target was last seen
	Visible  bool   // +0x90 == 1: the pawn sees it now
	Ally     bool   // +0x319: of the controller's own team
	// Character and Participant are the record's +0xA0 bits 0 and 18 (m_onlyCharacters, m_onlyGameParticipants).
	Character, Participant bool
	// NotVisibleFor is +0x110 (AIRecordFloatClass), VisibleFor +0x114 (AIRecordFloat2Class), seconds.
	NotVisibleFor, VisibleFor float64
	// Health is the target's share of its health, clamped to [0, 1], 0 without a health component: the console build's writer
	// 0x2492720 fills it at +0x304 (its selector score 0x24DED20 reads it; no PC reader is found, as no PC writer).
	Health float64
}

// AIRecordsAsker is a context that holds a controller's per-target table itself: its records and its pawn's place (hasPawn
// false: no pawn); known is false for an entity it keeps no table of, and the classes then ask AIRecordAsker as before.
type AIRecordsAsker interface {
	AIRecords(controller uint32) (records []AITargetRecord, pawn Vec3, hasPawn, known bool)
}

// aiRecords is the table of the controller where the context keeps one.
func aiRecords(ctx Context, controller uint32) ([]AITargetRecord, Vec3, bool, bool) {
	if a, ok := ctx.(AIRecordsAsker); ok {
		return a.AIRecords(controller)
	}
	return nil, Vec3{}, false, false
}

// AIPropPositionClass reads a perceived entity's position. DATA: the console registers position type 0 as
// LastKnownPosition. INFERRED: use the position held by the perceiver's target record (+0x50 PC), which stays
// where the target was last seen. In 0x1150 n43 an empty answer instead makes the distance expression compare
// zeros, allowing the controller to request quick melee outside its authored range.
const AIPropPositionClass = "STUConfigVarAIPropPosition"

func aiPropPosition(o Config, ctx Context) Value {
	if data.Int(o["m_positionType"]) != 0 {
		return ctx.Native(o)
	}
	target := ToEntity(Evaluate(o["m_propID"], ctx))
	controller := ToEntity(Evaluate(o["m_perceiver"], ctx))
	records, _, _, known := aiRecords(ctx, controller)
	if !known {
		return ctx.Native(o)
	}
	if ValidEntity(target) {
		for _, r := range records {
			if r.Entity == target {
				return r.Position
			}
		}
	}
	return nil
}

// aiRecordFloat is AIRecordFloatClass's or AIRecordFloat2Class's value: no value where the context knows no record table of
// the entity m_perceiver names, the class's no-record answer where the table holds no record of m_target, the record's float
// where the context keeps the table (AIRecordsAsker), Native where it only knows a record is held.
func aiRecordFloat(class string, o Config, ctx Context) (Value, bool) {
	if records, _, _, known := aiRecords(ctx, ToEntity(Evaluate(o["m_perceiver"], ctx))); known {
		target := ToEntity(Evaluate(o["m_target"], ctx))
		for _, r := range records {
			if r.Entity != target || !ValidEntity(target) {
				continue
			}
			if class == AIRecordFloatClass {
				return r.NotVisibleFor, true
			}
			return r.VisibleFor, true
		}
		if class == AIRecordFloatClass {
			return float64(math.MaxFloat32), true
		}
		return nil, true
	}
	a, ok := ctx.(AIRecordAsker)
	if !ok {
		return nil, false
	}
	owner := ToEntity(Evaluate(o["m_perceiver"], ctx))
	target := ToEntity(Evaluate(o["m_target"], ctx))
	held, known := a.AIRecord(owner, target)
	held = held && ValidEntity(target) // no record names no entity (target 0 asks the table for any)
	switch {
	case !known:
		return nil, true
	case held:
		return ctx.Native(o), true
	case class == AIRecordFloatClass:
		return float64(math.MaxFloat32), true
	}
	return nil, true
}

// AIRecordCountClass is STUConfigVarGetNumVisibleAITargets {m_targeter (+0x10) the controller, m_optWithinRange (+0x18) a range (0x8f62e0, a float),
// m_includeAllies (+0x20), m_onlyGameParticipants (+0x28), m_onlyCharacters (+0x30) bools (0x90bfc0)}. CODE 0xcd6190: no component 70 on the
// entity m_targeter names, no value (0xcd6778); else 0xbc8040 counts the records of component 70's table (+0x98, walked by
// 0x762ad0) whose +0x90 is 1, within the range of the controller's pawn (squared distance to the record's +0x50, when the
// range is above 0), and that pass the flags (bit 2 m_includeAllies lets a record with +0x319 set count, bit 1 m_onlyGameParticipants wants
// +0xA0 bit 18, bit 0 m_onlyCharacters wants +0xA0 bit 0), answered as an int (0xf66e10, type 2); no pawn (0xda5e40) counts 0.
// The server answers 0 for a control that holds no record and leaves one that holds a record to Native (the records'
// fields are unread, as for AIRecordFloatClass). The hero bots' 0x456 n146 asks it "== 0" of the range #4074 + 2.
const AIRecordCountClass = "STUConfigVarGetNumVisibleAITargets"

// aiRecordCount is AIRecordCountClass's value: from the table where the context keeps it (0xbc8040's tests), else as above.
func aiRecordCount(o Config, ctx Context) (Value, bool) {
	if records, pawn, hasPawn, known := aiRecords(ctx, ToEntity(Evaluate(o["m_targeter"], ctx))); known {
		if !hasPawn {
			return 0, true
		}
		within := Float(Evaluate(o["m_optWithinRange"], ctx))
		allies, participants, characters := Truthy(Evaluate(o["m_includeAllies"], ctx)), Truthy(Evaluate(o["m_onlyGameParticipants"], ctx)),
			Truthy(Evaluate(o["m_onlyCharacters"], ctx))
		count := 0
		for _, r := range records {
			switch {
			case !r.Visible, r.Ally && !allies, participants && !r.Participant, characters && !r.Character:
			case within > 0 && squaredDistance(r.Position, pawn) > within*within:
			default:
				count++
			}
		}
		return count, true
	}
	a, ok := ctx.(AIRecordAsker)
	if !ok {
		return nil, false
	}
	held, known := a.AIRecord(ToEntity(Evaluate(o["m_targeter"], ctx)), 0)
	switch {
	case !known:
		return nil, true
	case held:
		return ctx.Native(o), true
	}
	return 0, true
}

// AIRecordNearestClass is STUConfigVarGetClosestAITarget {m_targeter (+0x10) the controller, m_includeAllies (+0x18) a bool (0x90bfc0)}. CODE 0xcd0650:
// no component 70 on the entity m_targeter names (the same encrypted type key 0x9B5175927A195769 / 0x190F02EA706F9322 as
// AIRecordCountClass), no value (0xcd0bb1); else 0xbc7860 walks component 70's table (+0x98, 0x762ad0) for the record whose
// +0x50 is nearest the controller's pawn (squared distance below FLT_MAX 0x2610804, 0xbc7e5e..0xbc7e94), a record with
// +0x319 set taken only with m_includeAllies, and answers its entity (+0x18); no pawn (0xda5e40, 0xbc78d8) or no record taken: the
// invalid entity (0x3241288). The server answers the invalid entity for a control that holds no record and leaves one that
// holds a record to Native (the records' positions are unread, as for AIRecordCountClass). The hero bots' graphs 0xB15, 0xC0E
// and 0xC83 compare it with the fire target (STUConfigVarGetAITarget) and measure their distance to it.
const AIRecordNearestClass = "STUConfigVarGetClosestAITarget"

// aiRecordNearest is AIRecordNearestClass's value: from the table where the context keeps it (0xbc7860's walk: every record,
// seen now or not, an ally's only with m_includeAllies), else as above.
func aiRecordNearest(o Config, ctx Context) (Value, bool) {
	if records, pawn, hasPawn, known := aiRecords(ctx, ToEntity(Evaluate(o["m_targeter"], ctx))); known {
		allies := Truthy(Evaluate(o["m_includeAllies"], ctx))
		best, bestD := uint32(InvalidEntity), float64(math.MaxFloat32)
		for _, r := range records {
			if d := squaredDistance(r.Position, pawn); hasPawn && (!r.Ally || allies) && d < bestD {
				best, bestD = r.Entity, d
			}
		}
		return Entity{ID: best}, true
	}
	a, ok := ctx.(AIRecordAsker)
	if !ok {
		return nil, false
	}
	held, known := a.AIRecord(ToEntity(Evaluate(o["m_targeter"], ctx)), 0)
	switch {
	case !known:
		return nil, true
	case held:
		return ctx.Native(o), true
	}
	return Entity{ID: InvalidEntity}, true
}

// squaredDistance is the squared metres between two points.
func squaredDistance(a, b Vec3) float64 {
	dx, dy, dz := a.X-b.X, a.Y-b.Y, a.Z-b.Z
	return dx*dx + dy*dy + dz*dz
}
