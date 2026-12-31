// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"math"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The states that hold a factor on an entity while they are on, after commit 02f3128c
// (nodes/scale.go, nodes/pawn_settings.go). A world that is none of the interfaces leaves the state plain.

// ScaleWorld is a world that keeps the size multiplier of its entities' bodies.
type ScaleWorld interface {
	// SetScale makes the entity's size multiplier what the state key says while it is on (on), or lets it go (not on). The
	// multiplier of an entity is the last one set by a state that is on, 1 when none is.
	SetScale(entity uint32, scale float64, key *runtime.State, on bool)
}

// entityScale is STUStatescriptStateSetScale: while it is on, the size multiplier of m_target's body (this entity when it names none) is
// m_scale. Every hero's root graph has one with the value (the hero's own factor from its table, 1 when it has none) times
// the entity's scale STUConfigVarGetEntityScale, so the multiplier of a body is that factor the instant the script begins. STUConfigVarGetEntityScale itself
// keeps answering the definition's scale: the expression reads it, so feeding the multiplier back would compound it at every
// re-evaluation.
//
// entityScale holds a body scale multiplier while active (from m_scale, evaluated via STUConfigVarGetEntityScale).
type entityScale struct {
	runtime.Base
	entity uint32
}

func (e *entityScale) OnEnter() { e.apply() }

func (e *entityScale) DependencyChanged() { e.apply() }

func (e *entityScale) apply() {
	world, ok := e.Inst.Comp.World.(ScaleWorld)
	if !ok || !e.Active {
		return
	}
	entity := e.Inst.Comp.Entity
	if cfg := e.Field("m_target"); cfg != nil {
		entity = entityField(e.Inst, cfg)
	}
	var value float64
	var isNumber bool
	switch v := e.EvalField(stuname.M_scale_40AF7E2D, true).(type) {
	case float64:
		value, isNumber = v, true
	case int:
		value, isNumber = float64(v), true
	}
	if !expr.ValidEntity(entity) || !isNumber || value <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	if e.entity != 0 && e.entity != entity {
		world.SetScale(e.entity, 0, e.State, false)
	}
	e.entity = entity
	world.SetScale(entity, expr.F32(value), e.State, true)
}

func (e *entityScale) OnEnd(finished bool) {
	if world, ok := e.Inst.Comp.World.(ScaleWorld); ok && e.entity != 0 {
		world.SetScale(e.entity, 0, e.State, false)
	}
	e.entity = 0
}

// FactorTableWorld is a world that applies a table of identifier-keyed factors to an entity while a state is on.
type FactorTableWorld interface {
	// SetFactorTable says the state holds the factor table asset (a 0x05C... asset) on the entity (on) or no longer does.
	SetFactorTable(entity uint32, key *runtime.State, table uint64, on bool)
}

// factorTableState is STUStatescriptStateAlwaysReceiveCrits (client: the generic state class, CODE): the pawn m_bodyEntity (the field the AI states use for
// their pawn) holds the table m_critInfo while the state is on: an asset of the type STUCritInfo (a list of {identifiers, float}
// entries and one float, MEASURED in the schema, the combat modifier's own shape) that the entity's damage and healing is scaled
// by. HYPOTHESIS for the purpose: a fortify-like status of two heroes' scripts. The tables are .05C assets the gathered data does
// not hold, so the engine applies a table it is given elsewhere (none yet: gap-engine-orders).
type factorTableState struct {
	runtime.Base
	held uint32
}

// pawn is the entity m_bodyEntity names, the graph's own entity when it is not given; 0 when it names none.
func (f *factorTableState) pawn() uint32 {
	if cfg := f.Field(stuname.M_bodyEntity); cfg != nil {
		if e := expr.ToEntity(f.Evaluate(cfg, false)); expr.ValidEntity(e) {
			return e
		}
		return 0
	}
	return f.Inst.Comp.Entity
}

func (f *factorTableState) OnEnter() {
	entity := f.pawn()
	if entity == 0 {
		return
	}
	f.held = entity
	if world, ok := f.Inst.Comp.World.(FactorTableWorld); ok {
		world.SetFactorTable(entity, f.State, data.GUID(f.Field(stuname.M_critInfo)), true)
	}
}

func (f *factorTableState) OnEnd(finished bool) {
	if f.held == 0 {
		return
	}
	entity := f.held
	f.held = 0
	if world, ok := f.Inst.Comp.World.(FactorTableWorld); ok {
		world.SetFactorTable(entity, f.State, data.GUID(f.Field(stuname.M_critInfo)), false)
	}
}

func registerHeldFactors(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &entityScale{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateSetScale)
	r.State(func(s *runtime.State) runtime.Hooks { return &factorTableState{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateAlwaysReceiveCrits)
}
