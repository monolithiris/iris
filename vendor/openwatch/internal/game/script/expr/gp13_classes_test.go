// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"math"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/playersettings"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// Catches: STUConfigVarGetLocalPPlayerSetting answering anything but the player's saved value of the setting, else the
// player settings table's Default (0x0D80000000006161) typed by the setting's class, for every instance the graphs carry
// (AbilityTimerRingOpacity float 1.0, 0x8BEC bool true, 0x7F5F bool false; 0x7F72 bool false, which Storm Rising's AI-mission
// script 0x197B reads, data/player_settings_174.json).
func TestPlayerSettingAsStock(t *testing.T) {
	want := map[string]expr.Value{"0x0D8000000000A1C7": 1.0, "0x0D80000000008BEC": true, "0x0D80000000007F5F": false, "0x0D80000000007F72": false}
	for _, o := range instancesOf(t, expr.PlayerSettingClass) {
		id := o["m_key"].(map[string]any)["m_value"].(map[string]any)["m_id"].(string)
		expect, ok := want[id]
		if !ok {
			t.Fatalf("setting %s: not one of the known keys", id)
		}
		if got := expr.Evaluate(o, askCtx{classCtx: newClassCtx()}); got != expect {
			t.Errorf("setting %s unsaved: %v, want %v", id, got, expect)
		}
	}
	key := expr.Config{"$": stuname.STUPPlayerSettingKeyEnumeration, "m_value": map[string]any{"$": stuname.STUConfigVarEnumeration, "m_id": "0x0D8000000000A1C7", "m_type": "0x0C880000000000E0"}}
	o := expr.Config{"$": expr.PlayerSettingClass, "m_key": map[string]any(key)}
	saved := askCtx{classCtx: newClassCtx(), fact: int(math.Float32bits(0.5))}
	if got := expr.Evaluate(o, saved); got != 0.5 {
		t.Errorf("saved 0.5: %v", got)
	}
	if k := playersettings.Key(guidname.SettingsTablePlayer, guidname.IdentifierAbilityTimerRingOpacity); k != 0x00E0A1C7 {
		t.Errorf("key %08X, want 00E0A1C7", k)
	}
}
