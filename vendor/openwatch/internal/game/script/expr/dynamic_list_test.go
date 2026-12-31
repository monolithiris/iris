// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/expr"
)

// listCtx is a class context whose variables all hold one value.
type listCtx struct {
	*classCtx
	held expr.Value
}

func (c listCtx) Var(scope, id int) expr.Value { return c.held }

// Catches (dq10): a STUConfigVarDynamic holding a list read as a value gave the whole list; the client's value evaluator
// gives its first element and Int 0 for an empty list, while the reference read of
// list consumers keeps the list. Real instances of three heroes' graphs.
func TestDynamicListValueIsTheFirstElement(t *testing.T) {
	for hero, cfg := range harvest(t, "STUConfigVarDynamic", 3) {
		list := expr.Array{expr.I32(7), expr.I32(9)}
		ctx := listCtx{classCtx: newClassCtx(), held: list}
		if got := expr.Evaluate(cfg, ctx); got != expr.I32(7) {
			t.Errorf("%s: value of a list %v", hero, got)
		}
		if got := expr.EvaluateRef(cfg, ctx); !reflect.DeepEqual(got, list) {
			t.Errorf("%s: reference of a list %v", hero, got)
		}
		if got := expr.Evaluate(cfg, listCtx{classCtx: newClassCtx(), held: expr.Array{}}); got != expr.I32(0) {
			t.Errorf("%s: value of an empty list %v", hero, got)
		}
	}
}
