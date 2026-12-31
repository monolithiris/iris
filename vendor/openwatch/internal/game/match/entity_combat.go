// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"sync"
)

// These entries preserve the existing entity-specific combat policies. Muzzle
// points come from the primary volley (1689 n3, n21, n23); missionTarget is the
// server's existing rule for a destructible deployment outside the body roster.
//
//go:embed entity_combat.json
var entityCombatData []byte

type entityCombat struct {
	muzzles       []uint64
	missionTarget bool
}

var entityCombatProfiles = sync.OnceValue(func() map[uint64]entityCombat {
	var rows []struct {
		Definition    string   `json:"definition"`
		Muzzles       []string `json:"muzzles"`
		MissionTarget bool     `json:"missionTarget"`
	}
	if err := json.Unmarshal(entityCombatData, &rows); err != nil {
		panic(err)
	}
	identifier := func(value string) uint64 {
		id, err := strconv.ParseUint(value, 16, 64)
		if err != nil {
			panic(err)
		}
		if id == 0 {
			panic("zero entity combat identifier")
		}
		return id
	}
	out := make(map[uint64]entityCombat, len(rows))
	for _, row := range rows {
		id := identifier(row.Definition)
		if _, exists := out[id]; exists {
			panic("duplicate entity combat definition")
		}
		profile := entityCombat{missionTarget: row.MissionTarget}
		for _, point := range row.Muzzles {
			profile.muzzles = append(profile.muzzles, identifier(point))
		}
		out[id] = profile
	}
	return out
})

func combatProfile(definition uint64) entityCombat {
	return entityCombatProfiles()[definition]
}
