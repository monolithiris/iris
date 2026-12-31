// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package rulesets

import (
	"encoding/json"
	"fmt"
	"strconv"

	"openwatch/internal/game/script/expr"
)

// Premade is a premade ruleset of a queue card (STUGameRuleset), after commit c6a7e5c6
// (script/rulesets/premade.go): the game mode it plays, the players of each team and the values it sets over the mode's own
// (Competitive Rules 0x2548 true in the competitive ones, a score to win).
type Premade struct {
	GUID   uint64
	Mode   uint64
	Teams  map[int]int // the players of each team, keyed by the asset's team number
	Values map[int]expr.Value
	// TeamRules are the rules a team of the ruleset sets for itself (STUGameRulesetTeam), by team number.
	TeamRules map[int]TeamRule
}

// TeamRule is a ruleset team's own rules: the heroes it may play (m_availableHeroes: the object's class and its m_heroes;
// HeroClass "" for no object, which refuses no hero), the ruleset values it sets for its players (m_allHeroBodyVars: Total Mayhem's
// 0x2537/0x2538/0x253C) and those it sets for one hero of it (m_bodyVars, by hero GUID: Total Mayhem's 0x2540 for D.Va).
type TeamRule struct {
	HeroClass string
	Heroes    []uint64
	// Skins is the team's forced appearance by the theme's own hero binding.
	Skins  map[uint64]uint64
	Values map[int]expr.Value
	Body   map[uint64]map[int]expr.Value
}

type teamRuleFile struct {
	Heroes *struct {
		Class string   `json:"class"`
		List  []string `json:"list"`
	} `json:"heroes"`
	Skins    map[string]string                     `json:"skins"`
	Values   map[string]json.RawMessage            `json:"values"`
	BodyVars map[string]map[string]json.RawMessage `json:"bodyVars"`
}

func parseValues(values map[string]json.RawMessage, into map[int]expr.Value) error {
	for key, value := range values {
		k, err := strconv.ParseUint(key, 0, 32)
		if err != nil {
			return fmt.Errorf("key %q: %w", key, err)
		}
		v, err := ParseValue(value)
		if err != nil {
			return fmt.Errorf("key %s: %w", key, err)
		}
		into[int(k)] = v
	}
	return nil
}

func parseTeamRule(f teamRuleFile) (TeamRule, error) {
	r := TeamRule{Values: map[int]expr.Value{}, Body: map[uint64]map[int]expr.Value{}}
	for hero, theme := range f.Skins {
		h, err := strconv.ParseUint(hero, 0, 64)
		if err != nil {
			return r, fmt.Errorf("skin hero %q: %w", hero, err)
		}
		s, err := strconv.ParseUint(theme, 0, 64)
		if err != nil {
			return r, fmt.Errorf("skin theme %q: %w", theme, err)
		}
		if h == 0 || s == 0 {
			return r, fmt.Errorf("skin binding has empty hero or theme")
		}
		if r.Skins == nil {
			r.Skins = map[uint64]uint64{}
		}
		r.Skins[h] = s
	}
	if f.Heroes != nil {
		r.HeroClass = f.Heroes.Class
		for _, h := range f.Heroes.List {
			g, err := strconv.ParseUint(h, 0, 64)
			if err != nil {
				return r, fmt.Errorf("hero %q: %w", h, err)
			}
			r.Heroes = append(r.Heroes, g)
		}
	}
	if err := parseValues(f.Values, r.Values); err != nil {
		return r, err
	}
	for hero, values := range f.BodyVars {
		g, err := strconv.ParseUint(hero, 0, 64)
		if err != nil {
			return r, fmt.Errorf("body hero %q: %w", hero, err)
		}
		r.Body[g] = map[int]expr.Value{}
		if err := parseValues(values, r.Body[g]); err != nil {
			return r, err
		}
	}
	return r, nil
}

// PremadeSet is the premade rulesets of the install and the ones each queue card lists, in the card's order. The zero
// value (and nil) holds none.
type PremadeSet struct {
	rulesets   map[uint64]Premade
	cards      map[uint64][]uint64
	difficulty map[uint64]uint64
}

// ParsePremade reads the "gameRulesets" section of the graph data (stu/graphmap, gamerulesets.go): {"rulesets": {GUID: {"mode",
// "teams": {team: players}, "values", "values2"}}, "cards": {GUID: [ruleset GUID...]}, "cardDifficulty": {card GUID: identifier}}.
// Values use ParseValue. The second list wins over the first for a key both hold.
func ParsePremade(raw []byte) (*PremadeSet, error) {
	var file struct {
		Rulesets map[string]struct {
			Mode      string                     `json:"mode"`
			Teams     map[string]int             `json:"teams"`
			Values    map[string]json.RawMessage `json:"values"`
			Values2   map[string]json.RawMessage `json:"values2"`
			TeamRules map[string]teamRuleFile    `json:"teamRules"`
		} `json:"rulesets"`
		Cards      map[string][]string `json:"cards"`
		Difficulty map[string]string   `json:"cardDifficulty"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("premade rulesets: %w", err)
	}
	s := &PremadeSet{rulesets: map[uint64]Premade{}, cards: map[uint64][]uint64{}}
	if file.Difficulty != nil {
		s.difficulty = make(map[uint64]uint64, len(file.Difficulty))
	}
	for text, r := range file.Rulesets {
		guid, err := strconv.ParseUint(text, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("premade rulesets: ruleset %q: %w", text, err)
		}
		mode, err := strconv.ParseUint(r.Mode, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("premade rulesets: mode %q of %s: %w", r.Mode, text, err)
		}
		p := Premade{GUID: guid, Mode: mode, Teams: map[int]int{}, Values: map[int]expr.Value{}}
		for team, n := range r.Teams {
			number, err := strconv.Atoi(team)
			if err != nil {
				return nil, fmt.Errorf("premade rulesets: team %q of %s: %w", team, text, err)
			}
			p.Teams[number] = n
		}
		for team, f := range r.TeamRules {
			number, err := strconv.Atoi(team)
			if err != nil {
				return nil, fmt.Errorf("premade rulesets: team rule %q of %s: %w", team, text, err)
			}
			rule, err := parseTeamRule(f)
			if err != nil {
				return nil, fmt.Errorf("premade rulesets: team %d of %s: %w", number, text, err)
			}
			if p.TeamRules == nil {
				p.TeamRules = map[int]TeamRule{}
			}
			p.TeamRules[number] = rule
		}
		for _, values := range []map[string]json.RawMessage{r.Values, r.Values2} {
			for key, value := range values {
				k, err := strconv.ParseUint(key, 0, 32)
				if err != nil {
					return nil, fmt.Errorf("premade rulesets: key %q of %s: %w", key, text, err)
				}
				v, err := ParseValue(value)
				if err != nil {
					return nil, fmt.Errorf("premade rulesets: key %s of %s: %w", key, text, err)
				}
				p.Values[int(k)] = v
			}
		}
		s.rulesets[guid] = p
	}
	for text, list := range file.Cards {
		card, err := strconv.ParseUint(text, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("premade rulesets: card %q: %w", text, err)
		}
		for _, item := range list {
			guid, err := strconv.ParseUint(item, 0, 64)
			if err != nil {
				return nil, fmt.Errorf("premade rulesets: ruleset %q of card %s: %w", item, text, err)
			}
			s.cards[card] = append(s.cards[card], guid)
		}
	}
	for text, value := range file.Difficulty {
		card, err := strconv.ParseUint(text, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("premade rulesets: difficulty card %q: %w", text, err)
		}
		id, err := strconv.ParseUint(value, 0, 64)
		if err != nil {
			return nil, fmt.Errorf("premade rulesets: difficulty %q of card %s: %w", value, text, err)
		}
		s.difficulty[card] = id
	}
	return s, nil
}

// CardDifficulty returns the card's difficulty, zero for a card without one.
// The bool is false for older graph data that did not record card difficulties.
func (s *PremadeSet) CardDifficulty(card uint64) (uint64, bool) {
	if s == nil || s.difficulty == nil {
		return 0, false
	}
	return s.difficulty[card], true
}

// Of is the ruleset a queue card plays a game mode with: the card's ruleset for the mode. false for a card the install does
// not know, or one that lists none for the mode. MEASURED (the install's 112 rulesets of 190 cards): no card lists two
// rulesets of one mode, so the team sizes pick nothing (vm's pick by them is left out).
func (s *PremadeSet) Of(card, mode uint64) (Premade, bool) {
	if s == nil {
		return Premade{}, false
	}
	for _, guid := range s.cards[card] {
		if p, ok := s.ByGUID(guid, mode); ok {
			return p, true
		}
	}
	return Premade{}, false
}

// ByGUID returns the selected premade ruleset when it belongs to the requested mode.
func (s *PremadeSet) ByGUID(guid, mode uint64) (Premade, bool) {
	if s != nil {
		if p, ok := s.rulesets[guid]; ok && p.Mode == mode {
			return p, true
		}
	}
	return Premade{}, false
}
