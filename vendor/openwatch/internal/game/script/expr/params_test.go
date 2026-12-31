// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// The m_spreadProgressOverride of graph 0x254 n25 (DATA): param(831) ^ 3, opcodes 13, 6, 28 with the float literal 3. The
// volley evaluates it with the spread's progress pushed as parameter 0x33F.
// Catches: a parameter an evaluation is given not read by its expression, or one given leaking past it.
func TestAnEvaluationReadsTheParametersItIsGiven(t *testing.T) {
	t.Parallel()
	cfg := expr.Config{"$": stuname.STUConfigVarExpressionTyped, "m_expression": map[string]any{
		"$": "STUConfigVarExpressionData", "m_dynamicVars": []any{map[string]any{"$": "STUConfigVarDynamic", "m_identifier": 831}},
		"m_floatLiterals": []any{3.0}, "m_opcodes": []any{13, 0, 6, 0, 28, 0},
	}}
	c := newClassCtx()
	if got := expr.Evaluate(cfg, expr.WithParams(c, map[int]expr.Value{831: 0.5})); got != 0.125 {
		t.Errorf("with the progress 0.5 the override is %#v, want 0.125", got)
	}
	if got := expr.Evaluate(paramOf(831), c); got != nil {
		t.Errorf("the context underneath answers %#v for the parameter, want none", got)
	}
}
