// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package catalog

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"openwatch/internal/guid"
	"openwatch/internal/jsonx"
)

// Season is a competitive season's queue cards (0C7), from data/game_queues_174.json: the season's own card and
// the open queue card that names it as its parent, from season 23.
type Season struct {
	Number   int
	Card     uint64
	OpenCard uint64 // 0 when the season has no open queue card
}

// LoadSeasons reads the competitive seasons, by number. A missing file means none.
func LoadSeasons(dataDir string) (map[int]Season, error) {
	var file struct {
		Cards jsonx.Object `json:"cards"`
	}
	seasons := map[int]Season{}
	found, err := jsonx.ReadFile(filepath.Join(dataDir, "game_queues_174.json"), &file)
	if err != nil || !found {
		return seasons, err
	}
	parents := map[uint64]uint64{}
	for _, m := range file.Cards {
		var card struct {
			Competitive bool    `json:"competitive"`
			Parent      *string `json:"parent"`
			Season      int     `json:"season"`
		}
		if err := json.Unmarshal(m.Value, &card); err != nil {
			return nil, fmt.Errorf("catalog: card %s: %w", m.Key, err)
		}
		key, err := guid.Parse(m.Key)
		if err != nil {
			return nil, fmt.Errorf("catalog: card %s: %w", m.Key, err)
		}
		if card.Competitive && card.Parent != nil {
			parent, err := guid.Parse(*card.Parent)
			if err != nil {
				return nil, fmt.Errorf("catalog: card %s parent: %w", m.Key, err)
			}
			if _, taken := parents[parent]; !taken {
				parents[parent] = key
			}
		}
		if card.Competitive && card.Season > 0 {
			if _, taken := seasons[card.Season]; taken {
				return nil, fmt.Errorf("catalog: two cards of season %d", card.Season)
			}
			seasons[card.Season] = Season{Number: card.Season, Card: key}
		}
	}
	for n, s := range seasons {
		s.OpenCard = parents[s.Card]
		seasons[n] = s
	}
	return seasons, nil
}
