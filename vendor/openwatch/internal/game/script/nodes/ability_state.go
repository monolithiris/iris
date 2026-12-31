// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// abilityStateVars are the Ability fields STUStatescriptActionSetAbilityValue writes, by its mode m_abilityValueType: 0 the cooldown variable (+0x198),
// 1 m_forCode_ChargeVar (+0x1E0), 2 m_forCode_ResourceVar (+0x1E8). (mode 0, 1, 2, any other
// writes nothing).
var abilityStateVars = [...]string{"m_out_CooldownVar", stuname.M_forCode_ChargeVar, stuname.M_forCode_ResourceVar}

// showAbilityState is STUStatescriptActionSetAbilityValue, "Show an ability's state", the action of the Workshop
// graphs 2735 / 29B4 / 29B5 (Set Ability Cooldown / Charge / Resource by their values: mode 0 / 1 / 2). It evaluates the entity
// m_entity (+0x90; an absent field is the none entity, so nothing is written), the logical button m_logicalButton (+0x98) and
// the float m_value (+0xA0, absent 0), finds that entity's statescript component, and on it the Ability
// for the button (: the first Ability whose m_holdButton (+0x150) or m_startButton (+0x158) evaluates to the button, a 0
// button matching none); then it writes the value to the Ability's variable for the mode in the Ability's own instance
// . A write of the cooldown variable restarts the
// cooldown from the value (Ability.VarWritten). The out plug follows in every case (HYPOTHESIS: slot 10 only returns
// whether it wrote; the Workshop graphs' "action finished" node hangs off it).
func showAbilityState(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	defer inst.Follow(node, "m_outPlug", nil)
	mode := data.Int(node.Fields[stuname.M_abilityValueType])
	if mode < 0 || mode >= len(abilityStateVars) {
		return true
	}
	entity := expr.ToEntity(inst.EvalFieldOf(node.Class, node.Fields, "m_entity", nil, false))
	if entity == 0 {
		return true
	}
	button := expr.Int(inst.EvalFieldOf(node.Class, node.Fields, "m_logicalButton", nil, false))
	value := 0.0
	if node.Fields["m_value"] != nil {
		value = expr.F32(expr.Float(inst.EvalFieldOf(node.Class, node.Fields, "m_value", nil, false)))
	}
	comp := statescriptOf(inst, entity)
	if comp == nil || button == 0 {
		return true
	}
	ability := abilityOnButton(comp, button)
	if ability == nil {
		return true
	}
	target, ok := expr.Lvalue(ability.Field(abilityStateVars[mode]))
	// a queued write of the Ability's instance; the Ability's
	// restart then starts the cooldown at the body's next stop, as the client's does (Instance.WriteQueued)
	ability.Inst.WriteQueued(target, ok, value)
	return true
}

// statescriptOf is the statescript component of entity: the instance's own, else the one a Launcher world runs for it.
func statescriptOf(inst *runtime.Instance, entity uint32) *runtime.Component {
	if entity == inst.Comp.Entity {
		return inst.Comp
	}
	if launcher, ok := inst.Comp.World.(Launcher); ok {
		return launcher.LaunchOn(entity)
	}
	return nil
}

// abilityOnButton is: the first active Ability of comp whose m_holdButton or m_startButton is button.
func abilityOnButton(comp *runtime.Component, button int) *runtime.State {
	for _, inst := range comp.Instances() {
		for _, state := range inst.States() {
			if _, ok := stateOf[*Ability](state); !ok || !state.Active {
				continue
			}
			for _, field := range [...]string{stuname.M_holdButton, stuname.M_startButton} {
				if cfg := state.Field(field); cfg != nil {
					if b := expr.Int(state.Evaluate(cfg, false)); b != 0 && b == button {
						return state
					}
				}
			}
		}
	}
	return nil
}

// ClearCooldown is the Workshop's Set Ability Cooldown with the value 0 on this Ability (showAbilityState, mode 0): a queued
// write of 0 to its cooldown variable in its own instance, so the cooldown restarts from 0 at the body's next stop
// (VarWritten), as the client's does. It reports whether a cooldown was left to clear; an Ability with no cooldown variable, or
// none left, is not written.
func (a *Ability) ClearCooldown() bool {
	target, ok := expr.Lvalue(a.Field(abilityStateVars[0]))
	if !ok || (a.remaining() <= 0 && a.CooldownLeft() <= 0) {
		return false
	}
	a.Inst.WriteQueued(target, true, 0.0)
	return true
}

// maxCharges is the variable that holds the most charges of an ability with charges (DATA: 0x24 n18, 0x96A n59, 0xEDD n49, 0x157E n8).
const maxCharges = 0xB5

// Refill gives the Ability its charges and its resource back, as far as it has any (the .nocd test command).
func (a *Ability) Refill() {
	fill := func(name string, most expr.VarRef) {
		target, ok := expr.Lvalue(a.Field(name))
		if !ok || most.ID == 0 {
			return
		}
		full := a.Inst.FindVar(most.Scope, most.ID, false)
		now := a.Inst.FindVar(target.Scope, target.ID, false)
		if full != nil && now != nil && expr.Float(now.Value()) < expr.Float(full.Value()) {
			a.Inst.WriteQueued(target, true, full.Value())
		}
	}
	fill(stuname.M_forCode_ChargeVar, expr.VarRef{Scope: expr.InstanceScope, ID: maxCharges})
	if most, ok := expr.Lvalue(a.Field("m_forCode_ResourceMaxVar")); ok {
		fill(stuname.M_forCode_ResourceVar, most)
	}
}

// OnButton is abilityOnButton's test of one Ability: its hold or start button is button (0 matches none).
func (a *Ability) OnButton(button int) bool {
	start, hold, _ := a.buttons()
	return button != 0 && (start == button || hold == button)
}
