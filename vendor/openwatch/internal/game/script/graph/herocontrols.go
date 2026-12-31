// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graph

import (
	"encoding/json"

	"openwatch/internal/game/script/data"
)

// Control is one of a hero's options on the Controls page ("hold or toggle", "prefers the beam target"). The hero's graphs read it as
// an entity variable, which the client never fills, so the server writes it.
type Control struct {
	// ID is the variable: the setting's identifier without its GUID type (its low 48 bits).
	ID int
	// Float says the setting is a number; else it is a bool, with Default 0 or 1.
	Float   bool
	Default float64
}

// controlRecord is a control in the "heroControls" section (graphmap.Mapper.HeroControls).
type controlRecord struct {
	ID      string  `json:"id"`
	Float   bool    `json:"float"`
	Default float64 `json:"default"`
}

// parseControls reads the "heroControls" section: the controls every hero has and those of each hero.
func (s *Store) parseControls(raw json.RawMessage) error {
	var section struct {
		Common []controlRecord            `json:"common"`
		Heroes map[string][]controlRecord `json:"heroes"`
	}
	if err := json.Unmarshal(raw, &section); err != nil {
		return err
	}
	heroes := make(map[uint64][]Control, len(section.Heroes))
	for hero, records := range section.Heroes {
		heroes[data.GUID(hero)] = appendControls(nil, records)
	}
	s.commonControls, s.heroControls = appendControls([]Control{}, section.Common), heroes
	return nil
}

func appendControls(list []Control, records []controlRecord) []Control {
	for _, r := range records {
		list = append(list, Control{ID: int(data.GUID(r.ID) & 0xFFFFFFFFFFFF), Float: r.Float, Default: r.Default})
	}
	return list
}

// HeroControls are the controls only this hero has, in the install's order; nil for a hero with none.
func (s *Store) HeroControls(hero uint64) []Control {
	if s == nil {
		return nil
	}
	return s.heroControls[hero]
}

// CommonControls lists what is bound for all heroes alike.
func (s *Store) CommonControls() []Control {
	if s == nil {
		return nil
	}
	return s.commonControls
}
