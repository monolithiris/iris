// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// paramOf is a config var reading a parameter (opcode 13), as 0x1225 n302's m_eachValue reads param(142).
func paramOf(id int) expr.Config {
	return expr.Config{"$": stuname.STUConfigVarExpressionTyped, "m_expression": map[string]any{
		"$": "STUConfigVarExpressionData", "m_dynamicVars": []any{map[string]any{"$": "STUConfigVarDynamic", "m_identifier": id}},
		"m_opcodes": []any{13, 0, 0},
	}}
}

// Catches: STUConfigVarArrayMap (1225 n302 PlayScript's targets; Workshop Kill's) answering null.: each element's value
// replaced by m_eachValue evaluated with param 142 = the value and param 12 = the index; a source that is no list stays one
// value; no source: no value; no mapper: the source as it is.
func TestAListIsMappedThroughItsExpression(t *testing.T) {
	t.Parallel()
	c := newClassCtx()
	cfg := expr.Config{"$": expr.MapListClass, stuname.M_array: configList(5, 6), stuname.M_eachValue: paramOf(12)}
	if got, want := expr.EvaluateRef(cfg, c), (expr.Array{0, 1}); !reflect.DeepEqual(got, want) {
		t.Errorf("mapped by index = %#v, want %#v", got, want)
	}
	if got := expr.Evaluate(cfg, c); got != 0 {
		t.Errorf("by value = %#v, want the first element", got)
	}
	cfg[stuname.M_eachValue] = paramOf(142)
	if got, want := expr.EvaluateRef(cfg, c), expr.EvaluateRef(configList(5, 6), c); !reflect.DeepEqual(got, want) {
		t.Errorf("mapped by value = %#v, want %#v", got, want)
	}
	delete(cfg, stuname.M_eachValue)
	if got, want := expr.EvaluateRef(cfg, c), expr.EvaluateRef(configList(5, 6), c); !reflect.DeepEqual(got, want) {
		t.Errorf("no mapper = %#v, want %#v", got, want)
	}
	if got := expr.EvaluateRef(expr.Config{"$": expr.MapListClass}, c); got != nil {
		t.Errorf("no source = %#v, want none", got)
	}
}
