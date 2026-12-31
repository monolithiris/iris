// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

type numberedCtx struct {
	*classCtx
	n int
}

func (c numberedCtx) InstanceNumber() (int, bool) { return c.n, true }

// Catches: STUConfigVarGetStatescriptInstanceID other than the evaluating instance's number as an int (a signed 16-bit word) when the key
// or the entity is unset, an answer where the context knows no instance, or an answer for the keyed form.
func TestAnInstanceNumberIsTheEvaluatingInstance(t *testing.T) {
	t.Parallel()
	base := newClassCtx()
	base.owner = expr.Entity{ID: 77}
	ctx := numberedCtx{base, 7}
	if got := expr.Evaluate(expr.Config{"$": expr.InstanceNumberClass}, ctx); got != 7 {
		t.Errorf("unkeyed: %#v, want 7", got)
	}
	if got := expr.Evaluate(expr.Config{"$": expr.InstanceNumberClass}, numberedCtx{newClassCtx(), 0x18000}); got != -0x8000 {
		t.Errorf("wide id: %#v, want the low word signed", got)
	}
	owner := map[string]any{"$": "STUConfigVarGetOwner"}
	key := map[string]any{"$": "STUConfigVarInt", "m_value": 3}
	if got := expr.Evaluate(expr.Config{"$": expr.InstanceNumberClass, "m_entity": owner}, ctx); got != 7 {
		t.Errorf("entity without key: %#v, want 7", got)
	}
	if got := expr.Evaluate(expr.Config{"$": expr.InstanceNumberClass, "m_scriptGUID": key, "m_entity": owner}, ctx); got == 7 {
		t.Errorf("keyed: answered with the own number")
	}
	if got := expr.Evaluate(expr.Config{"$": expr.InstanceNumberClass}, newClassCtx()); got == 7 {
		t.Errorf("no instance: %#v", got)
	}
}
