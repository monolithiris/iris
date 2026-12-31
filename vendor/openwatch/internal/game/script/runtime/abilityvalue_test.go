// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
)

func abilityState(inst *Instance, index int, start int, cooldown float64) *State {
	node := &graph.Node{Class: abilityClass, Fields: map[string]any{
		"m_startButton":     map[string]any{"$": "STUConfigVarInt", "m_value": start},
		"m_out_CooldownVar": map[string]any{"$": "STUConfigVarFloat", "m_value": cooldown},
	}}
	s := &State{Inst: inst, Node: node, Index: index, Active: true}
	inst.states = append(inst.states, s)
	return s
}

// Catches: STUConfigVarGetAbilityValue's ability lookup other than the one active Ability state whose button is asked, its field
// as a float in its own instance; an answer for another entity, or for two matching states, whose order is not read.
func TestAnAbilityValueIsTheButtonsAbilityState(t *testing.T) {
	t.Parallel()
	c := NewComponent(Config{Names: &expr.Names{}})
	c.Entity = 9
	inst := &Instance{Comp: c, ID: 1, Initialized: true}
	c.instances.set(1, inst)
	abilityState(inst, 0, 36, 2.5)
	abilityState(inst, 1, 37, 4)
	off := abilityState(inst, 2, 38, 1)
	off.Active = false
	ctx := inst.Context(nil)
	for _, tc := range []struct {
		entity       uint32
		button       int
		field        string
		want         expr.Value
		found, known bool
	}{
		{9, 36, "m_out_CooldownVar", 2.5, true, true},
		{9, 37, "m_out_CooldownVar", 4.0, true, true},
		{9, 37, "", 0.0, true, true},
		{9, 38, "m_out_CooldownVar", nil, false, true},
		{9, 40, "m_out_CooldownVar", nil, false, true},
		{8, 36, "m_out_CooldownVar", nil, false, false},
	} {
		v, found, known := ctx.AbilityValue(tc.entity, tc.button, tc.field)
		if v != tc.want || found != tc.found || known != tc.known {
			t.Errorf("entity %d button %d %q: %v %v %v, want %v %v %v", tc.entity, tc.button, tc.field, v, found, known, tc.want, tc.found, tc.known)
		}
	}
}

// Catches: two active Ability states on the same button answered by either one.
func TestTwoAbilitiesOnOneButtonAreUnknown(t *testing.T) {
	t.Parallel()
	c := NewComponent(Config{Names: &expr.Names{}})
	c.Entity = 9
	inst := &Instance{Comp: c, ID: 1, Initialized: true}
	c.instances.set(1, inst)
	abilityState(inst, 0, 36, 2.5)
	abilityState(inst, 1, 36, 4)
	if _, _, known := inst.Context(nil).AbilityValue(9, 36, "m_out_CooldownVar"); known {
		t.Errorf("two matches answered")
	}
}
