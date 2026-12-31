// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"math"
	"slices"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// The target selectors (STUStatescriptStateTargetSelector*) and target filters (STUStatescriptStateTargetFilterBase's
// children), which the AI graphs turn on to say how a controller rates what it can target (0xD7C, every Nulltrooper; 0x13E9,
// the Enforcer): each candidate's score is the sum of what the selectors that are on give it, a filter or a selector may reject
// it, and the best is the target. Every state names the fire-control slot it rates for (m_targetingID, the base class's
// field): only the states of the slot being picked apply. The states have no client code (static analysis absence: no PC, no
// console record), so the formulas follow the field names and the values in the data (INFERRED).
// STUStatescriptStateLimitedAIPerceptionList narrows the candidates to its allow list (0xD7B: a unit that goes for the payload).
// Not read here: STUStatescriptStatePetMasterTargetFilter (m_rejectPetMaster 1 on the hero pets' 0x0070 n10, 0x00CE n6, 0x0191 n6,
// 0x153A n6), which the role table does not hold, so it is no request; the team pain TargetSelectorTeamPainFrom rates is the
// host's (PainHost), which applies the data's settings since 20784a30a (STUGenericSettings_AITeamEnemyDamageKillData
// 0x0CA...128: m_teamMaxPain 2400, m_teamPainDecayRate 20, m_teamKillPainBonus 100, m_teamKillTimeout 90; how they combine is
// INFERRED there, combat's team pain).
const (
	selectRange    = "STUStatescriptStateTargetSelectorRange"
	selectCanSee   = "STUStatescriptStateTargetSelectorCanSee"
	selectProperty = "STUStatescriptStateTargetSelectorProperty"
	selectDamaged  = "STUStatescriptStateTargetSelectorDamagedFrom"
	selectTeamPain = "STUStatescriptStateTargetSelectorTeamPainFrom"
	selectScripted = "STUStatescriptStateTargetSelectorScriptedBonus"
	selectHealth   = "STUStatescriptStateTargetSelectorHealthPercentage"
	selectInFOV    = "STUStatescriptStateTargetSelectorInFOV"
	selectSeenTime = "STUStatescriptStateTargetSelectorSeenTime"
	filterAllies   = "STUStatescriptStateAlliesTargetFilter"
	filterCanSee   = "STUStatescriptStateCanSeeTargetFilter"
	filterRange    = "STUStatescriptStateRangeEnvelopeTargetFilter"
	limitedList    = "STUStatescriptStateLimitedAIPerceptionList"
	allowListField = "m_entitiesAllowlist" // m_entitiesAllowlist

	// remoteCandidateParam is the parameter a selector's m_remoteCondition reads the candidate from (0xD7C n6 opcode 13 of #92).
	remoteCandidateParam = 92
)

var targetSelectors = map[string]bool{selectRange: true, selectCanSee: true, selectProperty: true, selectDamaged: true,
	selectTeamPain: true, selectScripted: true, selectHealth: true, selectInFOV: true, selectSeenTime: true, filterAllies: true,
	filterCanSee: true, filterRange: true, limitedList: true}

// allowLists is the one class AllowList reads: a selection of it alone has the allow list a slot's selection has, as every slot's
// selection holds the allow list states.
var allowLists = map[string]bool{limitedList: true}

// TargetSelection is the authored selector and filter set of one fire-control slot, shared by made and player-slot controllers.
type TargetSelection struct{ states []nodes.AIState }

// TargetSelectors are the selector and filter states that are on for a slot (their m_targetingID; unset reads slot 0), and the
// allow list, which names no slot.
func TargetSelectors(ai interface {
	StatesOf(map[string]bool) []nodes.AIState
}, slot int) TargetSelection {
	states := TargetStates(ai)
	return TargetSelection{slotStates(states[:0], states, slot)} // StatesOf gives a new list each call (driver.AIEngine.StatesOf): it is kept in place
}

// TargetStates are the selector, filter and allow list states that are on, gathered once for SelectionOf to split by slot.
func TargetStates(ai interface {
	StatesOf(map[string]bool) []nodes.AIState
}) []nodes.AIState {
	return ai.StatesOf(targetSelectors)
}

// SelectionOf is TargetSelectors of a slot over states TargetStates gathered; it leaves states as they were.
func SelectionOf(states []nodes.AIState, slot int) TargetSelection {
	return TargetSelection{slotStates(nil, states, slot)}
}

// slotStates appends the states of a slot, and the allow lists, to out.
func slotStates(out, states []nodes.AIState, slot int) []nodes.AIState {
	for _, st := range states {
		if st.Class == limitedList || int(expr.Float(st.Fields["targetingID"])) == slot {
			out = append(out, st)
		}
	}
	return out
}

// Named reports whether a filter or selector that is on names the slot.
func (s TargetSelection) Named() bool {
	return slices.ContainsFunc(s.states, func(st nodes.AIState) bool { return st.Class != limitedList })
}

// RequestsAllies reports whether this slot has an active allies-only filter.
func (s TargetSelection) RequestsAllies() bool {
	for _, st := range s.states {
		if v := st.Fields["rejectAllies"]; st.Class == filterAllies && v != nil && !expr.Truthy(v) {
			return true
		}
	}
	return false
}

// AllowList is the allow list of a LimitedAIPerceptionList state that is on; false when none is.
func (s TargetSelection) AllowList() ([]uint32, bool) {
	var list []uint32
	listed := false
	for _, st := range s.states {
		if st.Class == limitedList {
			list, listed = expr.Entities(st.Read(allowListField, 0, nil)), true
		}
	}
	return list, listed
}

// PainHost is a Host that knows what hits have been dealt: the damage a foe did to a pawn in the last seconds, all it has done to the
// pawn's side, and the share of its health a foe has left (false: unknown).
type PainHost interface {
	DamageFrom(pawn, foe uint32) float64
	TeamPainFrom(foe uint32) float64
	HealthShare(foe uint32) (float64, bool)
}

// Candidate is one entity a controller may target, as its pawn knows it: the metres to where it was last seen, whether it is
// seen now, whether it is of the pawn's team, the cosine between the pawn's facing and the way to it (TargetSelectorInFOV),
// the seconds it has been seen without a break or not seen since (its record's +0x114 and +0x110), and its record's health
// fraction (expr.AITargetRecord.Health; Recorded false: an allow list's entry with no record, whose health is not known).
type Candidate struct {
	Entity                uint32
	Distance              float64
	Visible, Ally         bool
	Facing                float64
	VisibleFor, UnseenFor float64
	Health                float64
	Recorded              bool
}

// Pick is the candidate the selection rates best, the nearer of two that score alike; 0 for none it accepts.
func (s TargetSelection) Pick(pawn uint32, candidates []Candidate, pain PainHost) uint32 {
	best, bestScore, bestDistance, found := uint32(0), math.Inf(-1), math.Inf(1), false
	for _, c := range candidates {
		score, ok := s.Rate(pawn, c, pain)
		if ok && (!found || score > bestScore || score == bestScore && c.Distance < bestDistance) {
			best, bestScore, bestDistance, found = c.Entity, score, c.Distance, true
		}
	}
	return best
}

// Rate is the score of a candidate; false when an authored filter or selector rejects it.
func (s TargetSelection) Rate(pawn uint32, c Candidate, pain PainHost) (float64, bool) {
	score := 0.0
	for _, st := range s.states {
		number := func(field string) float64 { return expr.Float(st.Read(field, 0, nil)) }
		switch st.Class {
		case filterAllies:
			// m_rejectAllies (1 on all 12 of the units' nodes, 0x13E9 n12, 0x0DEE n7, 0x0D9F n10, 0x0DF0 n6, 0x0EA2 n6): a candidate of
			// the pawn's own team is no target of the slot
			if c.Ally && expr.Truthy(st.Fields["rejectAllies"]) {
				return 0, false
			}
		case filterCanSee:
			// m_rejectCantSee (1 on Bastion's 0x0DF0 n16 and 0x0EA2 n16): a candidate the pawn does not see now is no target
			if !c.Visible && expr.Truthy(st.Fields["rejectCantSee"]) {
				return 0, false
			}
		case filterRange:
			// INFERRED from the names (no client code): a candidate farther than m_rejectBeyondRange or nearer than
			// m_rejectWithinRange is no target of the slot, where the node sets them (14 nodes: 8 m on 0x00CE n7, 25 m on
			// 0x0DE7 n30, 30 m on three; the near bound 0 on ten)
			if beyond := st.Read("m_rejectBeyondRange", 0, nil); beyond != nil && c.Distance > expr.Float(beyond) {
				return 0, false
			}
			if within := st.Read("m_rejectWithinRange", 0, nil); within != nil && c.Distance < expr.Float(within) {
				return 0, false
			}
		case selectSeenTime:
			// INFERRED from the names (no client code; 0x0BBB n47, 0x0C5B n46, both AI heroes'): a candidate seen now scores
			// from 0 up to m_maxScore over its first m_timeForMaxScore seconds in sight; one out of sight scores m_maxScore
			// falling to 0 over m_timeFromMaxScoreToNoScore seconds since it was last seen
			if c.Visible {
				score += ramp(c.VisibleFor, 0, number("m_timeForMaxScore"), 0, number("m_maxScore"))
			} else {
				score += ramp(c.UnseenFor, 0, number("m_timeFromMaxScoreToNoScore"), number("m_maxScore"), 0)
			}
		case selectRange:
			near, far := number("m_rangeForNearScore"), number("m_rangeForFarScore")
			score += ramp(c.Distance, near, far, number("m_nearScore"), number("m_farScore"))
		case selectCanSee:
			if c.Visible {
				score += number("m_canSeeScore")
			}
		case selectInFOV:
			// the cosine of the angle off the pawn's facing: below m_rejectBelowDotValue rejected, else m_minScore at
			// m_fovBelowDotMinScore and below, m_maxScore at m_fovAboveDotMaxScore and above (0x0C40 n65: -0.1 and 0.8, 0 to 4)
			if below := st.Read("m_rejectBelowDotValue", 0, nil); below != nil && c.Facing < expr.Float(below) {
				return 0, false
			}
			score += ramp(c.Facing, number("m_fovBelowDotMinScore"), number("m_fovAboveDotMaxScore"), number("m_minScore"), number("m_maxScore"))
		case selectProperty:
			if expr.Truthy(st.Read("m_remoteCondition", remoteCandidateParam, expr.Entity{ID: c.Entity})) {
				if expr.Truthy(st.Read("m_rejectIfTrue", 0, nil)) {
					return 0, false
				}
				score += number("m_modifierIfTrue")
			}
		case selectDamaged:
			if pain != nil && pain.DamageFrom(pawn, c.Entity) > 0 {
				score += number("m_maxScore")
			}
		case selectTeamPain:
			if pain != nil {
				score += ramp(pain.TeamPainFrom(c.Entity), number("m_teamPainForMinScore"), number("m_teamPainForMaxScore"), number("m_minScore"), number("m_maxScore"))
			}
		case selectScripted:
			if named, ok := st.Read("m_forEntity", 0, nil).(expr.Entity); ok && named.ID == c.Entity {
				score += number("m_scriptedModifier")
			}
		case selectHealth:
			// the record's health fraction, which the 's score reads (+0x304); an allow list's entry with
			// no record (the server's own candidate, INFERRED) is rated by the host's share as before
			share, ok := c.Health, c.Recorded
			if !ok && pain != nil {
				share, ok = pain.HealthShare(c.Entity)
			}
			if !ok {
				continue
			}
			if over := st.Read("m_rejectOverPercentage", 0, nil); over != nil && share > expr.Float(over) {
				return 0, false
			}
			if under := st.Read("m_rejectUnderPercentage", 0, nil); under != nil && share < expr.Float(under) {
				return 0, false // 0.75 on one node (INFERRED, the name)
			}
			score += ramp(share, number("m_percentageForMinScore"), number("m_percentageForMaxScore"), number("m_minScore"), number("m_maxScore"))
		}
	}
	return score, true
}

// ramp is the line from atFrom at from to atTo at to, held at its ends.
func ramp(value, from, to, atFrom, atTo float64) float64 {
	if from == to {
		return atTo
	}
	t := max(0, min(1, (value-from)/(to-from)))
	return atFrom + t*(atTo-atFrom)
}

// Facing is the cosine between a facing's way on the ground and the way from one point to another on the ground; 1 for one
// place or no facing.
func Facing(forward, from, to expr.Vec3) float64 {
	dx, dz := to.X-from.X, to.Z-from.Z
	n, f := math.Hypot(dx, dz), math.Hypot(forward.X, forward.Z)
	if n < 1e-9 || f < 1e-9 {
		return 1
	}
	return (forward.X*dx + forward.Z*dz) / (n * f)
}

// Candidates are the controller's candidates from its engine's table (driver.AIEngine.Records), or the allow list's entries
// where one is on (seen as their records say, placed where the host has them), each with the metres from at and the facing.
func Candidates(records []expr.AITargetRecord, allow []uint32, listed bool, at, forward expr.Vec3, place func(uint32) (expr.Vec3, bool)) []Candidate {
	distance := func(to expr.Vec3) float64 {
		return math.Sqrt((to.X-at.X)*(to.X-at.X) + (to.Y-at.Y)*(to.Y-at.Y) + (to.Z-at.Z)*(to.Z-at.Z))
	}
	var out []Candidate
	if listed {
		for _, entity := range allow {
			if expr.NoEntity(entity) {
				continue
			}
			c := Candidate{Entity: entity}
			to, placed := place(entity)
			for _, r := range records {
				if r.Entity == entity {
					c.Visible, c.Ally, c.VisibleFor, c.UnseenFor = r.Visible, r.Ally, r.VisibleFor, r.NotVisibleFor
					c.Health, c.Recorded = r.Health, true
					if !placed {
						to, placed = r.Position, true
					}
				}
			}
			if !placed {
				continue
			}
			c.Distance, c.Facing = distance(to), Facing(forward, at, to)
			out = append(out, c)
		}
		return out
	}
	for _, r := range records {
		out = append(out, Candidate{Entity: r.Entity, Distance: distance(r.Position), Visible: r.Visible, Ally: r.Ally, Facing: Facing(forward, at, r.Position),
			VisibleFor: r.VisibleFor, UnseenFor: r.NotVisibleFor, Health: r.Health, Recorded: true})
	}
	return out
}
