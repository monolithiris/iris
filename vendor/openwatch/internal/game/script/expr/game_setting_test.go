// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// Catches (tb4): STUConfigVarGetAITuningValue's third field m_srcEntityOverride (an entity expression beside the identifier in 25 of its 84 uses)
// was ignored, so the setting was the asking instance's even when the data names another entity. With the entity: that
// entity's variable of the key, else the default (never the instance's own setting).
func TestAGameSettingWithAnEntityIsThatEntitysVariable(t *testing.T) {
	cfg := expr.Config{
		"$":                             expr.GameSettingClass,
		stuname.M_varID:                 map[string]any{"$": "STUConfigVarIdentifier", "m_identifier": "0x0D80000000001961"},
		stuname.M_defaultValue_A53100D5: map[string]any{"$": "STUConfigVarInt", "m_value": float64(8)},
		stuname.M_srcEntityOverride:     map[string]any{"$": stuname.STUConfigVarGetOwner},
	}
	ctx := &rulesetCtx{classCtx: *newClassCtx(), vars: map[uint32]expr.Value{}}
	ctx.owner = expr.Entity{ID: 5}
	if got := expr.Int(expr.Evaluate(cfg, ctx)); got != 8 {
		t.Fatalf("entity 5 without the variable: got %v, want the default 8", got)
	}
	ctx.vars[5] = float64(3)
	if got := expr.Int(expr.Evaluate(cfg, ctx)); got != 3 {
		t.Fatalf("entity 5 with the variable 3: got %v, want 3", got)
	}
}
