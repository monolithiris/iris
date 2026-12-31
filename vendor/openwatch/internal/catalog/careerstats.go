// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// data/lobby_career_stats_174.json: the career profile's stat lists, as 27202 carries them. "heroes" maps a hero
// (075, written 0x02E...; one entry stands for all heroes) or a role (01C, 0x0D8...) to the stats (062, 0x086...)
// it counts (27202 +0x90); "maps" maps a map (0x080...) to its stats (27202 +0xC0). Both keep the file order.

package catalog

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"openwatch/internal/guid"
	"openwatch/internal/jsonx"
)

const careerStatsFile = "lobby_career_stats_174.json"

// StatList is the stats one hero, role or map counts.
type StatList struct {
	Owner uint64
	Stats []uint64
}

// CareerStats are the career profile's stat lists.
type CareerStats struct {
	Heroes []StatList
	Maps   []StatList
}

// LoadCareerStats reads the career profile's stat lists. A missing file means none.
func LoadCareerStats(dataDir string) (CareerStats, error) {
	var file struct {
		Heroes jsonx.Object `json:"heroes"`
		Maps   jsonx.Object `json:"maps"`
	}
	found, err := jsonx.ReadFile(filepath.Join(dataDir, careerStatsFile), &file)
	if err != nil || !found {
		return CareerStats{}, err
	}
	var out CareerStats
	if out.Heroes, err = statLists(file.Heroes); err != nil {
		return CareerStats{}, fmt.Errorf("catalog: career stats of heroes: %w", err)
	}
	if out.Maps, err = statLists(file.Maps); err != nil {
		return CareerStats{}, fmt.Errorf("catalog: career stats of maps: %w", err)
	}
	return out, nil
}

func statLists(o jsonx.Object) ([]StatList, error) {
	out := make([]StatList, 0, len(o))
	for _, m := range o {
		owner, err := guid.Parse(m.Key)
		if err != nil {
			return nil, err
		}
		var texts []string
		if err := json.Unmarshal(m.Value, &texts); err != nil {
			return nil, fmt.Errorf("%s: %w", m.Key, err)
		}
		stats, err := parseGUIDs(texts)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m.Key, err)
		}
		out = append(out, StatList{Owner: owner, Stats: stats})
	}
	return out, nil
}
