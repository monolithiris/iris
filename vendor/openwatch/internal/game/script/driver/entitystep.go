// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
)

// The entity-step classes {m_currentBody entity (+0x10), m_filter (+0x18)}: the entity after (or before) m_currentBody in entity
// id order among the world's entities that pass m_filter for the asking instance, wrapping round. The death camera's target
// steps (graph 0x1CB n135/n136/n238/n240) feed the body they return back in as the current body (var 536).
const (
	// NextEntityClass is STUConfigVarGetGameModeParticipantBodyNext, stock evaluator: the current entity (+0x10 evaluated, vt+0x20) is
	// turned into a controller id (StepCursor; the invalid id or one of low 29 bits all
	// set reads 0), which bounds a first walk of the world's entities (on the
	// world vt+0x240) that keeps the least id above it passing the filter; none
	// found, a second walk keeps the least id of all that passes. Nothing
	// passing: the invalid id.
	NextEntityClass = "STUConfigVarGetGameModeParticipantBodyNext"
	// PrevEntityClass is STUConfigVarGetGameModeParticipantBodyPrev, stock evaluator: the same walks backwards for the greatest id below the
	// current one, then, none found, the greatest id of all
	//
	PrevEntityClass = "STUConfigVarGetGameModeParticipantBodyPrev"
)

// EntityStep answers NextEntityClass and PrevEntityClass for an instance through a world's entity list (the one-shot search
// with the class's filter, ids ascending); handled false for another class or a world that lists none.
func EntityStep(cfg expr.Config, instance *runtime.Instance, lister nodes.EntityLister) (expr.Value, bool) {
	class, _ := cfg["$"].(string)
	if (class != NextEntityClass && class != PrevEntityClass) || instance == nil || lister == nil {
		return nil, false
	}
	current := uint32(expr.InvalidEntity)
	if cfg["m_currentBody"] != nil {
		current = expr.ToEntity(instance.Evaluate(cfg["m_currentBody"], nil))
	}
	if !expr.ValidEntity(current) {
		current = 0
	}
	if cl, ok := lister.(ControlLister); ok {
		if pairs, listed := cl.ListControlled(instance, data.Obj(cfg["m_filter"])); listed {
			if facts := cursorFacts(lister); facts != nil {
				current = StepCursor(current, facts)
			}
			return expr.Entity{ID: StepControlled(pairs, current, class == PrevEntityClass)}, true
		}
	}
	found, listed := lister.ListEntities(instance, nodes.TagFilter{}, false, data.Obj(cfg["m_filter"]))
	if !listed {
		return nil, false
	}
	return expr.Entity{ID: StepEntity(found, current, class == PrevEntityClass)}, true
}

// Controlled is an entity that carries component 44 (a player's possession data) and the body its control slot names
// (+0xd0, EntityFacts.Controlled).
type Controlled struct{ Player, Body uint32 }

// ControlLister is a world whose entity steps walk as the stock walks do: each walk entity's is its component 44's
// control slot,
// and an entity without one is passed over; m_filter is asked of that controlled body (vt+0x150 with its id
// +0xb0), the order is the walk entity's own id
// and the answer is the body's id. ListControlled gives the entities with a
// controlled body whose body passes the filter for the instance, the dead ones included (the walk tests no death);
// listed false: no such list, the one-shot search answers.
type ControlLister interface {
	ListControlled(inst *runtime.Instance, filter data.Object) ([]Controlled, bool)
}

// StepCursor is the id the controlled walks compare with, the controller id of the current entity (calls
// with r8 = 0, which looks the id up and tail-calls; the result's entity id; console
// ): an entity with component 43 (STUPossessableComponent, Possessable) stands for its possessor (comp 43 +0xd8
// looked up, console) when that carries component 44, an entity without 43 for itself when it carries
// 44; anything else (unknown, no possessor, no 44) reads 0. A player's body thus steps from its player's place in the walk.
func StepCursor(current uint32, facts func(uint32) (EntityFacts, bool)) uint32 {
	if current == 0 {
		return 0
	}
	f, ok := facts(current)
	if !ok {
		return 0
	}
	if f.Possessable && f.Controller != current {
		if current = f.Controller; current == 0 {
			return 0
		}
		if f, ok = facts(current); !ok {
			return 0
		}
	}
	if !f.Player {
		return 0
	}
	return current
}

// cursorFacts is what the world knows of the match's entities for StepCursor, nil when it knows none (the cursor stays the
// current id).
func cursorFacts(lister nodes.EntityLister) func(uint32) (EntityFacts, bool) {
	switch l := lister.(type) {
	case *BodyWorld:
		if l.FilterFacts != nil {
			return l.otherFacts
		}
	case PossessionFacts:
		return l.EntityFacts
	}
	return nil
}

// StepControlled compares the controller ids with current and returns the selected controller's body.
func StepControlled(pairs []Controlled, current uint32, prev bool) uint32 {
	ids := make([]uint32, 0, len(pairs))
	body := make(map[uint32]uint32, len(pairs))
	for _, p := range pairs {
		ids = append(ids, p.Player)
		body[p.Player] = p.Body
	}
	if id := StepEntity(ids, current, prev); id != expr.InvalidEntity {
		return body[id]
	}
	return expr.InvalidEntity
}

// StepEntity is the stock walk over ids that passed: the least id above current (prev: the greatest below it), else the least
// (greatest) of all; the invalid entity when none passed.
func StepEntity(found []uint32, current uint32, prev bool) uint32 {
	best, wrap := uint32(expr.InvalidEntity), uint32(expr.InvalidEntity)
	have, haveWrap := false, false
	for _, id := range found {
		if prev {
			if id < current && (!have || id > best) {
				best, have = id, true
			}
			if !haveWrap || id > wrap {
				wrap, haveWrap = id, true
			}
			continue
		}
		if id > current && (!have || id < best) {
			best, have = id, true
		}
		if !haveWrap || id < wrap {
			wrap, haveWrap = id, true
		}
	}
	if have {
		return best
	}
	return wrap
}
