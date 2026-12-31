// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import "openwatch/internal/game/script/data"

// AbilityVarClass is STUConfigVarGetAbilityValue {m_entity, m_logicalButton, m_abilityValueType}: a value of the ability the
// logical button drives on the entity. The client looks the entity up (ctx vt+0x90 table; none: no value), then:
// walks the entity's statescript component's list of STUStatescriptStateAbility states (by the class
// token) for the first whose m_holdButton (+0x150) or m_startButton (+0x158), each as an int, is the button (none: no
// value), and evaluates in that state's instance the field
// the enum m_abilityValueType picks: 0 m_out_CooldownVar (+0x198), 1 m_forCode_ChargeVar (+0x1E0), 2 m_forCode_ResourceVar (+0x1E8), 3 m_forCode_ResourceMaxVar
// (+0x1F0); another enum value answers 0. Written as a float.
const AbilityVarClass = "STUConfigVarGetAbilityValue"

// abilityModeFields are the Ability state's fields m_abilityValueType picks.
var abilityModeFields = [4]string{"m_out_CooldownVar", "m_forCode_ChargeVar", "m_forCode_ResourceVar", "m_forCode_ResourceMaxVar"}

// AbilityAsker is a context that knows the ability states of entities' statescripts. AbilityValue is the field's value of
// the ability state the button drives on the entity (field "" for an enum past the four: 0); found is false when no ability
// state has the button; known is false when the context cannot tell (another entity's statescript, or more than one match,
// whose order in the client's list is not read).
type AbilityAsker interface {
	AbilityValue(entity uint32, button int, field string) (v Value, found, known bool)
}

func abilityVar(o Config, ctx Context) (Value, bool) {
	a, ok := ctx.(AbilityAsker)
	if !ok {
		return nil, false
	}
	entity := ToEntity(Evaluate(o["m_entity"], ctx))
	button := Int(Evaluate(o["m_logicalButton"], ctx))
	if NoEntity(entity) {
		return nil, true
	}
	field := ""
	if mode := data.Int(o["m_abilityValueType"]); mode >= 0 && mode < len(abilityModeFields) {
		field = abilityModeFields[mode]
	}
	v, found, known := a.AbilityValue(entity, button, field)
	if !known {
		return nil, false
	}
	if !found {
		return nil, true
	}
	return v, true
}
