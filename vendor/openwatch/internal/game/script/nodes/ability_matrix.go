// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// MatrixShape is matrixShape for the bench matrix (match/matrix_bench_test.go): what in the ability's data can end its run
// (run, stop, hold, plug or bare) and what counts its uses (cooldown, charges or none).
func (a *Ability) MatrixShape() (ends, cool string) { return a.matrixShape() }

// MatrixButton is the logical button that starts the ability: its start button, else its hold button (Sombra's Hack
// 0xB1B n99 has no start button, only hold button 29: holding it starts the run).
func (a *Ability) MatrixButton() int {
	start, hold, _ := a.buttons()
	if start == 0 {
		return hold
	}
	return start
}

// MatrixPlacementAim tells whether a state is a placement aim (STUStatescriptStateFindGround): its ability waits for a confirm.
func MatrixPlacementAim(h runtime.Hooks) bool {
	_, ok := h.(*placementAim)
	return ok
}

// MatrixStarts is the number of runs the ability began (a run that ends within its tick, as a transition out of its
// state does, is never seen running between ticks).
func (a *Ability) MatrixStarts() int { return a.starts }

// MatrixCharges is the value of the ability's charge variable (m_forCode_ChargeVar) now; ok is false without one. It is the
// variable's value with its links: a charge counter links the variable, and its base stays the value last written.
func (a *Ability) MatrixCharges() (charges float64, ok bool) {
	target, has := expr.Lvalue(a.Field(stuname.M_forCode_ChargeVar))
	if !has || a.Inst == nil {
		return 0, false
	}
	v := a.Inst.FindVar(target.Scope, target.ID, false)
	if v == nil {
		return 0, false
	}
	return expr.Float(v.Value()), true
}

// MatrixCooldownNamed tells whether anything in the ability's graph other than its own m_out_CooldownVar names the
// cooldown variable (an instance variable is written only from inside its graph). The stock stop writes no
// cooldown and update only counts down what was written, so with no other node naming the variable the
// cooldown never starts, on the client too (Deadeye 0x22F n1, Sound Barrier 0x73A n24, Gravitic Flux 0x1E41 n3: var 61).
func (a *Ability) MatrixCooldownNamed() bool {
	target, ok := expr.Lvalue(a.Field("m_out_CooldownVar"))
	if !ok || a.Inst == nil || a.Inst.Graph == nil {
		return false
	}
	if target.Scope == expr.EntityScope {
		return true // an entity variable can be written by any graph of the entity
	}
	var names func(v any) bool
	names = func(v any) bool {
		switch t := v.(type) {
		case data.Object:
			if ref, ok := expr.Dynamic(t); ok && ref == target {
				return true
			}
			for _, x := range t {
				if names(x) {
					return true
				}
			}
		case []any:
			for _, x := range t {
				if names(x) {
					return true
				}
			}
		case []data.Object:
			for _, x := range t {
				if names(x) {
					return true
				}
			}
		}
		return false
	}
	for _, n := range a.Inst.Graph.Nodes {
		for k, v := range n.Fields {
			if n == a.Node && k == "m_out_CooldownVar" {
				continue
			}
			if names(v) {
				return true
			}
		}
	}
	return false
}
