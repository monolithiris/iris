// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

type abilityCtx struct {
	*classCtx
	asked []string
}

func (c *abilityCtx) AbilityValue(entity uint32, button int, field string) (expr.Value, bool, bool) {
	c.asked = append(c.asked, field)
	if entity != 77 || button != 36 {
		return nil, false, true
	}
	return 1.5, true, true
}

// Catches: STUConfigVarGetAbilityValue asking another field than the enum m_abilityValueType picks (0 m_out_CooldownVar, 1 m_forCode_ChargeVar,
// 2 m_forCode_ResourceVar, 3 m_forCode_ResourceMaxVar, others none), an answer for no ability on the button, or for an invalid entity.
func TestAnAbilityVarAsksTheFieldItsModePicks(t *testing.T) {
	t.Parallel()
	base := newClassCtx()
	base.owner = expr.Entity{ID: 77}
	owner := map[string]any{"$": "STUConfigVarGetOwner"}
	button := func(b int) map[string]any { return map[string]any{"$": "STUConfigVarInt", "m_value": b} }
	for mode, want := range []string{"m_out_CooldownVar", "m_forCode_ChargeVar", "m_forCode_ResourceVar", "m_forCode_ResourceMaxVar", ""} {
		ctx := &abilityCtx{classCtx: base}
		cfg := expr.Config{"$": expr.AbilityVarClass, "m_entity": owner, "m_logicalButton": button(36), "m_abilityValueType": mode}
		if got := expr.Evaluate(cfg, ctx); got != 1.5 || len(ctx.asked) != 1 || ctx.asked[0] != want {
			t.Errorf("mode %d: %v asked %v, want 1.5 asking %q", mode, got, ctx.asked, want)
		}
	}
	ctx := &abilityCtx{classCtx: base}
	if got := expr.Evaluate(expr.Config{"$": expr.AbilityVarClass, "m_entity": owner, "m_logicalButton": button(37)}, ctx); got != nil {
		t.Errorf("no ability on the button: %v, want no value", got)
	}
	if got := expr.Evaluate(expr.Config{"$": expr.AbilityVarClass, "m_logicalButton": button(36)}, ctx); got != nil || len(ctx.asked) != 1 {
		t.Errorf("no entity: %v (asked %v), want no value without asking", got, ctx.asked)
	}
}
