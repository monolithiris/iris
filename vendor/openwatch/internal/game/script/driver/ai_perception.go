// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import "openwatch/internal/game/script/expr"

// A controller's perception: the per-target table of its AI fire control (component 70 +0x98, expr.AITargetRecord), which the
// client's evaluators of AICanSeeTarget, AITargetNotVisibleTime, AITargetVisibleTime,
// GetNumVisibleAITargets and GetClosestAITarget read and nothing in the PC build writes. The
// writes it (console only: no PC twin; its offsets are the PC's less 0x10): walks the holders of component 70,
// takes each candidate (not of the pawn's team, not an ally while 0x20C is set, in the allow list when one is set) to the writer
// , which finds or inserts the candidate's record, stamps it with the pass, and fills the health fraction (+0x304,
// Perceived.Health), the IsAlliedTo byte and two
// team bytes (+0x30A, +0x30B: open), and adds the pass's seconds to the visible clock (+0x104) in state 1 or the not-visible
// clock (+0x100) in state 2. A switch to state 1 or to state 2 zeroes
// both clocks. erases every record the pass did not stamp. The engine writes the table from what its host perceives
// each tick (Perceive), and keeps to that:
// - NotVisibleFor is the seconds since the entity was last seen, 0 while it is seen; VisibleFor the seconds it has been
// seen without a break, 0 while it is not (the console's clocks from their switch; the Sniper's 0x1127 n51 tests its
// target's "> 2" before it gives up on it); GetClosestAITarget walks every record and the record holds a place (+0x50), so
// a target that stepped out of sight is still known where it was last seen;
// - a record goes the first pass its entity is not listed; an ally's record (+0x319) exists only when the host
// perceives allies (no DoNotPerceiveAllies state is on: PerceivesAllies).
// A record is made for every candidate the host lists, seen or not (calls for each candidate with no sight
// test before it: a new record is in state 2 until a sight test passes), so a unit with no line of sight to a foe still holds
// it and its target pick can take it (the Nulltroopers of Uprising's first terminal stood with an empty table while the
// player was out of their sight). INFERRED: a record never seen holds the place the host lists it at (the console's place
// +0x50 is stored only by the switch to state 1). INFERRED, the server's own where the console decides by code not ported:
// what is seen is the host's one sight test each tick (the console's tests up to five points of the target, again
// after 0.2 s, or after 0.15 to 0.3 s scaled by +0xFC, 1.25 times longer for a target behind, and drops a dead target to state
// 2); the candidates are the host's living foes, allies and allow list, within the perception range the host applies
//

// Perceived is one entity the host lists for a controller this tick: where it stands, whether the pawn sees it now, its kind
// and its health fraction (expr.AITargetRecord.Health).
type Perceived struct {
	Entity                 uint32
	Position               expr.Vec3
	Visible, Ally          bool
	Character, Participant bool
	Health                 float64
}

// targetRecord is one record of the table, with the times its floats are read from.
type targetRecord struct {
	expr.AITargetRecord
	seenAt, visibleSince float64
}

// doNotPerceiveAlliesClass is STUStatescriptStateDoNotPerceiveAllies (role kind marker, no field): every Talon unit's 0x142A n7
// and every Null Sector and hero-bodied unit's 0x0D80 n7, on while the global #7556 is 0 (n5), and the hero AI's 0x0456 n66.
const doNotPerceiveAlliesClass = "STUStatescriptStateDoNotPerceiveAllies"

// PerceivesAllies reports whether the controller perceives its allies: no DoNotPerceiveAllies state is on. INFERRED from the
// name, and from the table holding allies' records at all (the readers' m_includeAllies, +0x319).
func (e *AIEngine) PerceivesAllies() bool {
	for _, k := range e.order {
		if e.on[k].Class == doNotPerceiveAlliesClass {
			return false
		}
	}
	return true
}

// Perceive updates the table from what the host perceives at now (seconds): seen entities gain or refresh their record,
// records of entities the host no longer lists go. pawn is the controller's pawn's place.
func (e *AIEngine) Perceive(now float64, pawn expr.Vec3, seen []Perceived) {
	e.perceives, e.pawnAt, e.perceivedAt = true, pawn, now
	listed := make(map[uint32]bool, len(seen))
	for _, p := range seen {
		listed[p.Entity] = true
		r := e.records[p.Entity]
		if r == nil {
			r = &targetRecord{AITargetRecord: expr.AITargetRecord{Entity: p.Entity, Position: p.Position}, seenAt: now}
			if e.records == nil {
				e.records = map[uint32]*targetRecord{}
			}
			e.records[p.Entity] = r
			e.recordOrder = append(e.recordOrder, p.Entity)
		}
		r.Ally, r.Character, r.Participant, r.Health = p.Ally, p.Character, p.Participant, p.Health
		if p.Visible {
			if !r.Visible {
				r.visibleSince = now
			}
			r.seenAt, r.Position = now, p.Position
		}
		r.Visible = p.Visible
	}
	kept := e.recordOrder[:0]
	for _, id := range e.recordOrder {
		if listed[id] {
			kept = append(kept, id)
		} else {
			delete(e.records, id)
		}
	}
	e.recordOrder = kept
}

// Perceives reports whether the host has told the engine what it perceives: only then is the table the engine's.
func (e *AIEngine) Perceives() bool { return e.perceives }

// Records are the table at the last Perceive, oldest record first, and the pawn's place then.
func (e *AIEngine) Records() ([]expr.AITargetRecord, expr.Vec3) {
	out := make([]expr.AITargetRecord, 0, len(e.recordOrder))
	for _, id := range e.recordOrder {
		r := *e.records[id]
		if r.Visible {
			r.NotVisibleFor, r.VisibleFor = 0, e.perceivedAt-r.visibleSince
		} else {
			r.NotVisibleFor, r.VisibleFor = e.perceivedAt-r.seenAt, 0
		}
		out = append(out, r.AITargetRecord)
	}
	return out, e.pawnAt
}

// Record is the table's record of an entity; false for none.
func (e *AIEngine) Record(entity uint32) (expr.AITargetRecord, bool) {
	if _, ok := e.records[entity]; !ok {
		return expr.AITargetRecord{}, false
	}
	records, _ := e.Records()
	for _, r := range records {
		if r.Entity == entity {
			return r, true
		}
	}
	return expr.AITargetRecord{}, false
}

// Sees reports whether the pawn sees an entity now (its record's +0x90).
func (e *AIEngine) Sees(entity uint32) bool {
	r, ok := e.records[entity]
	return ok && r.Visible
}

// AIRecords implements runtime.AITables for the controller the world runs, once its engine perceives.
func (w *BodyWorld) AIRecords(controller uint32) ([]expr.AITargetRecord, expr.Vec3, bool, bool) {
	e := w.AI.Engine
	if e == nil || controller != w.AI.Controller || !e.Perceives() {
		return nil, expr.Vec3{}, false, false
	}
	records, pawn := e.Records()
	return records, pawn, true, true
}

// MayAimAt reports whether the latest engage state lets the pawn aim and fire at a target of its table: seen now, or unseen for
// less than the state's m_aimAtUnseenTimeLimit (unset on 18 of the units' 20 aim states: 0, not at all; the Heavy Assault's
// 0x1251 n26 0.5 s). INFERRED from the name (the state has no client code). Not read: m_aimAtLastKnownPosAfterTimeLimit (1 on
// 0x1251 n26 and the Sniper's 0x1138 n39, whose limit is -2), aiming at the record's place after the limit.
func (e *AIEngine) MayAimAt(target uint32) bool {
	r, ok := e.records[target]
	if !ok {
		return false
	}
	if r.Visible {
		return true
	}
	limit := 0.0
	if s, on := e.engageState(); on && s.Read != nil {
		limit = expr.Float(s.Read("m_aimAtUnseenTimeLimit", 0, nil))
	}
	return e.perceivedAt-r.seenAt < limit
}
