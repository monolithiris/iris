// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// Catches: STUConfigVarGetStringFromDisplayText handing on a value that is no text (or nothing) instead of the empty string. keeps
// a text asset (tag 4) or a string (tag 5) of m_displayText and writes the empty string for anything else.
func TestDisplayTextWrapperGivesTheEmptyStringForNoText(t *testing.T) {
	ctx := newClassCtx()
	for _, tc := range []struct {
		inner any
		want  expr.Value
	}{{5, ""}, {nil, ""}, {"abc", "abc"}} {
		if got := expr.Evaluate(expr.Config{"$": stuname.STUConfigVarGetStringFromDisplayText, "m_displayText": tc.inner}, ctx); got != tc.want {
			t.Errorf("E0A69706(%#v) = %#v, want %#v", tc.inner, got, tc.want)
		}
	}
}

// Catches: STUConfigVarAbilityCooldownDuration multiplying by 0 when its scalar config var gives no value; keeps the scalar 1 when
// +0x20 is absent or its evaluation fails, and takes max(scalar*base, least).
func TestCooldownDurationScalarWithNoValueIsOne(t *testing.T) {
	ctx := missCtx{newClassCtx()} // the scalar is a controller lookup that misses: no value
	cfg := expr.Config{"$": stuname.STUConfigVarAbilityCooldownDuration, stuname.M_baseDuration: 6.0, stuname.M_minDuration: 2.0,
		stuname.M_scalar: expr.Config{"$": expr.ControllerClass, stuname.M_controlledEntity: 5}}
	if got := expr.Float(expr.Evaluate(cfg, ctx)); got != 6 {
		t.Errorf("cooldown with an unanswered scalar = %v, want 6", got)
	}
}

// Catches: STUConfigVarPhysicalButton gating its reference on m_resourceKey as the shared resource evaluator does; its own evaluator
// writes the +0x28 reference and succeeds without reading the key.
func TestUngatedResourceIgnoresItsKey(t *testing.T) {
	cfg := expr.Config{"$": stuname.STUConfigVarPhysicalButton, "m_resourceKey": "0x28B8EBB462B83EEA", stuname.M_physicalButton_9D07CD91: "0x0D80000000000123"}
	if got := expr.Evaluate(cfg, newClassCtx()); got != (expr.Asset{GUID: guidname.IdentifierDistortionAmount}) {
		t.Errorf("BC6E605B with a key = %#v, want its own reference", got)
	}
}
