// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// AbilityKeep is what an active Ability of a body holds that a body made again for a server fault takes back (match
// restartBodyScript): the cooldown left and the values of its variables kept in its own instance (the charge, resource and
// stack variables the Ability names, abilityStateVars and m_out_StackVar, when they are instance variables; the entity's are
// carried with the entity's variables). Graph and Node name the Ability (its graph's index, the node's position): the same
// hero's new body runs the same graphs, so the same Ability comes again.
type AbilityKeep struct {
	Graph, Node int
	Cooldown    float64
	Vars        []KeptVar
}

// KeptVar is a variable's value to write back.
type KeptVar struct {
	Ref   expr.VarRef
	Value expr.Value
}

// abilityKeptFields are the Ability fields whose instance variables a kept Ability writes back.
var abilityKeptFields = [...]string{"m_forCode_ChargeVar", "m_forCode_ResourceVar", "m_out_StackVar"}

// KeepAbilities lists the active Abilities of comp with what they hold now.
func KeepAbilities(comp *runtime.Component) []AbilityKeep {
	var out []AbilityKeep
	for _, inst := range comp.Instances() {
		if inst.Graph == nil {
			continue
		}
		for _, state := range inst.States() {
			a, ok := stateOf[*Ability](state)
			if !ok || !state.Active {
				continue
			}
			k := AbilityKeep{Graph: inst.Graph.Index, Node: state.Node.Pos, Cooldown: a.remaining()}
			for _, field := range abilityKeptFields {
				ref, ok := expr.Lvalue(a.Field(field))
				if !ok || ref.Scope != expr.InstanceScope || ref.ID == 0 {
					continue
				}
				if v := inst.FindVar(ref.Scope, ref.ID, false); v != nil {
					if value := v.Value(); isPlainNumber(value) {
						k.Vars = append(k.Vars, KeptVar{Ref: ref, Value: value})
					}
				}
			}
			out = append(out, k)
		}
	}
	return out
}

// Restore writes what the Ability held into the same Ability of comp, when it is active there now: its variables, then the
// cooldown left through the cooldown variable, as the Workshop's Set Ability Cooldown restarts it (showAbilityState; a write
// of the variable restarts the cooldown from the value, Ability.VarWritten). It reports whether the Ability was found.
func (k AbilityKeep) Restore(comp *runtime.Component) bool {
	for _, inst := range comp.Instances() {
		if inst.Graph == nil || inst.Graph.Index != k.Graph {
			continue
		}
		for _, state := range inst.States() {
			a, ok := stateOf[*Ability](state)
			if !ok || !state.Active || state.Node.Pos != k.Node {
				continue
			}
			for _, v := range k.Vars {
				inst.Write(v.Ref, true, v.Value)
			}
			if target, ok := expr.Lvalue(a.Field("m_out_CooldownVar")); ok && (k.Cooldown > 0 || a.remaining() > 0) {
				inst.Write(target, true, k.Cooldown)
			}
			return true
		}
	}
	return false
}

// isPlainNumber says whether a variable's value is a number (int or float64): what a kept variable may be. A reference (an
// entity, an asset, an array) names what the old body had and is not carried.
func isPlainNumber(v expr.Value) bool {
	switch v.(type) {
	case int, float64:
		return true
	}
	return false
}

// IsPlainNumber is isPlainNumber for the match's carry of a body's entity variables.
func IsPlainNumber(v expr.Value) bool { return isPlainNumber(v) }
