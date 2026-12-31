// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// rulesetCtx answers its own ruleset "own", another entity's "of" + nothing else, and members from vars.
type rulesetCtx struct {
	classCtx
	vars map[uint32]expr.Value
	of   uint32
}

func (c *rulesetCtx) Member(entity uint32, id int) expr.Value { return c.vars[entity] }
func (c *rulesetCtx) Ruleset(key int) expr.Value              { return "own" }
func (c *rulesetCtx) EntityRuleset(entity uint32, key int) expr.Value {
	c.of = entity
	return "other"
}

// Catches (dq11): GetGameRulesetValue whose m_value is a member of another entity (owner.id(k) here; settings and
// pawn in the data) fell back to the own ruleset; the client's member writes the entity it read to the context
// (+0x230) and asks that entity's ruleset.
func TestRulesetFallbackIsTheReadEntitys(t *testing.T) {
	value := expr.Config{
		"$": "STUConfigVarExpression",
		"m_expression": map[string]any{
			"m_opcodes":     []any{float64(expr.OpConfig), float64(0), float64(expr.OpIdentifier), float64(0), float64(expr.OpMember), float64(expr.OpEnd)},
			"m_dynamicVars": []any{map[string]any{"$": "STUConfigVarDynamic", "m_identifier": float64(0x1234), stuname.M_global: true}},
		},
		"m_configVars": []any{map[string]any{"$": stuname.STUConfigVarGetOwner}},
	}
	cfg := expr.Config{"$": stuname.STUConfigVarGetGameRulesetValue, "m_value": value}
	ctx := &rulesetCtx{classCtx: *newClassCtx(), vars: map[uint32]expr.Value{}}
	ctx.owner = expr.Entity{ID: 5}
	if got := expr.Evaluate(cfg, ctx); got != "other" || ctx.of != 5 {
		t.Fatalf("null member of entity 5: got %v (ruleset of %d), want the ruleset of entity 5", got, ctx.of)
	}
	ctx.vars[5] = float64(3)
	if got := expr.Evaluate(cfg, ctx); got != float64(3) {
		t.Fatalf("set member: got %v, want its value", got)
	}
}
