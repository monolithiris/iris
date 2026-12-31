// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr

import (
	"math"
	"strconv"
	"sync"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/playersettings"
	"openwatch/internal/game/stu/stuname"
)

// PlayerSettingClass is STUConfigVarGetLocalPPlayerSetting {m_key: STUPPlayerSettingKeyEnumeration {m_value: an Enumeration (STUConfigVarEnumeration) of the player settings
// table 0x0C880000000000E0}}: the local player's value of a player setting (Ana's/Genji's/Wrecking Ball's "Show on screen"
// read AbilityTimerRingOpacity 0x0D8000000000A1C7): the key is the identifier record's
// ; finds the setting's entry and its class (IsA bool
// , / int, float, else float 0.0); the value is on the
// player's saved array (settings record +0x2e0, 16-byte entries, key at +8): a saved entry gives its 32 bits, no entry the
// entry's Default attribute. The defaults are
// data/player_settings_174.json (the table dumped from the install). The world answers the saved value (Fact with the key as
// the entity); a key the table lacks is left to Native.
const PlayerSettingClass = stuname.STUConfigVarGetLocalPPlayerSetting

var playerSettingDefaults = sync.OnceValue(func() map[uint64]playersettings.Setting {
	out := make(map[uint64]playersettings.Setting)
	for _, s := range playersettings.Defaults() {
		out[s.ID] = s
	}
	return out
})

// playerSetting is PlayerSettingClass's value: the saved value the world gives (raw 32 bits) else the table's default,
// typed by the setting's class.
func playerSetting(o Config, a Asker) (Value, bool) {
	key, _ := o["m_key"].(map[string]any)
	if key == nil {
		return nil, false
	}
	enum, _ := key["m_value"].(map[string]any)
	if enum == nil {
		return nil, false
	}
	table, id := guidField(enum["m_type"]), guidField(enum["m_id"])
	if table != guidname.SettingsTablePlayer {
		return nil, false
	}
	def, ok := playerSettingDefaults()[id]
	if !ok {
		return nil, false
	}
	bits := uint32(def.Default)
	if saved, known := a.Fact(PlayerSettingClass, def.Key, o); known && saved != nil {
		bits = uint32(ToInt(saved, 0))
	}
	switch def.Type {
	case "bool":
		return bits != 0, true
	case "int":
		return int(int32(bits)), true
	default:
		return F32(float64(math.Float32frombits(bits))), true
	}
}

// guidField reads a GUID field as the graph cache holds it ("0x..." text or a number); 0 for none.
func guidField(v any) uint64 {
	switch g := v.(type) {
	case string:
		n, _ := strconv.ParseUint(g, 0, 64)
		return n
	case float64:
		return uint64(g)
	case uint64:
		return g
	}
	return 0
}
