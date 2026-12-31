// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: MIT AND LicenseRef-OpenWatch-Snapshot-1.0

// Package playersettings reads the player's settings table for login and StateScript.
package playersettings

import (
	"encoding/json"
	"math"
	"strconv"
	"sync"

	"openwatch/data"
	"openwatch/internal/game/guidname"
)

// Setting holds the identifier, saved key and default bits read by the client.
type Setting struct {
	ID      uint64
	Key     uint32
	Type    string
	Default uint64
}

// Key combines the table and identifier indexes.
func Key(table, id uint64) uint32 { return uint32(table&0xFFFF)<<16 | uint32(id&0xFFFF) }

// Defaults returns the entries in table order.
var Defaults = sync.OnceValue(func() []Setting {
	var doc struct {
		Settings []struct {
			ID      string  `json:"id"`
			Type    string  `json:"type"`
			Default float64 `json:"default"`
		} `json:"settings"`
	}
	if err := json.Unmarshal(data.PlayerSettings, &doc); err != nil {
		panic("player_settings_174.json: " + err.Error())
	}
	out := make([]Setting, len(doc.Settings))
	for i, s := range doc.Settings {
		id, err := strconv.ParseUint(s.ID, 0, 64)
		if err != nil {
			panic("player_settings_174.json: " + err.Error())
		}
		bits := uint64(int64(s.Default))
		if s.Type == "float" {
			bits = uint64(math.Float32bits(float32(s.Default)))
		}
		out[i] = Setting{id, Key(guidname.SettingsTablePlayer, id), s.Type, bits}
	}
	return out
})
