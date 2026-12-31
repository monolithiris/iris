// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"fmt"
	"sort"

	"openwatch/internal/game/stu/stuname"
)

// The file types of the queue's rulesets (STUGameRuleset, GUIDs 0x0FD...) and of the queue cards that list them (0x063...).
const (
	gameRulesetType = 0x0C0
	queueCardType   = 0x0C7
)

// GameRulesets are the premade rulesets of the install's queue cards, after commit c6a7e5c6
// (stu/graphmap/gamerulesets.go): for each ruleset record (STUGameRuleset) the game mode its m_gamemode plays, the players of
// each team (m_teams: STUGameRulesetTeam m_numMembers, by its m_team) and the ruleset values it sets on top of the mode's
// (m_masterVars and m_globalAdminVars, STUGameModeVarValuePair, typed by the mode's schemas as a mode's own are: Modes); and for each
// queue card the rulesets its m_rulesets lists and its m_difficultyID. schemas is the Rulesets' "schemas". MEASURED (
// record 0x0FD000000000002B): an Assault ruleset of two teams of 6 that sets Competitive Rules 0x2548 to 1 and 0x2598 to the
// identifier 0x...2550. A team's own rules (STUGameRulesetTeam) are its "teamRules" entry: the heroes it may play
// (m_availableHeroes, as a mode team's: Modes), its ruleset values (m_allHeroBodyVars: Total Mayhem's 0x2537/0x2538/0x253C) and each
// hero's (m_bodyVars, STUGameModeBodyVars: m_hero and its m_vars); m_controllerVars is null in every ruleset of the install.
func (m *Mapper) GameRulesets(src Source, schemas Object) (Object, error) {
	// STUSkinBase stores the owning hero as a uint64. The theme list is not
	// parallel to m_heroes: preserve this binding instead of pairing by index.
	themeHeroes := map[uint64]uint64{}
	themeHero := func(theme uint64) (uint64, error) {
		if hero, ok := themeHeroes[theme]; ok {
			return hero, nil
		}
		doc, err := m.decode(src, theme)
		if err != nil {
			return 0, fmt.Errorf("skin theme %016X: %w", theme, err)
		}
		if len(doc.Instances) == 0 {
			return 0, fmt.Errorf("skin theme %016X has no root", theme)
		}
		hero := guidOfValue(m.newView(doc).field(doc.Instances[0], "m_associatedHero"))
		if hero == 0 {
			return 0, fmt.Errorf("skin theme %016X has no hero binding", theme)
		}
		themeHeroes[theme] = hero
		return hero, nil
	}
	schemaLists := map[uint64][]uint64{} // a mode's ruleset schemas, by the mode's GUID
	modeSchemas := func(mode uint64) ([]uint64, error) {
		if list, ok := schemaLists[mode]; ok {
			return list, nil
		}
		doc, err := m.decode(src, mode)
		if err != nil {
			return nil, fmt.Errorf("mode %016X: %w", mode, err)
		}
		var list []uint64
		if len(doc.Instances) > 0 {
			list = m.newView(doc).refList(doc.Instances[0], "m_gameRulesetSchemas")
		}
		schemaLists[mode] = list
		return list, nil
	}
	schemaNames := make([]string, 0, len(schemas))
	for name := range schemas {
		schemaNames = append(schemaNames, name)
	}
	sort.Strings(schemaNames)
	rulesets := Object{}
	guids := src.OfType(StoredType(gameRulesetType))
	sort.Slice(guids, func(i, j int) bool { return guids[i] < guids[j] })
	for _, g := range guids {
		doc, err := m.decode(src, g)
		if err != nil {
			return nil, fmt.Errorf("game ruleset %016X: %w", g, err)
		}
		if len(doc.Instances) == 0 {
			continue
		}
		v := m.newView(doc)
		inner := v.instance(doc.Instances[0], "m_gameMode")
		if inner == nil {
			continue
		}
		mode := v.ref(inner, "m_gameMode")
		list, err := modeSchemas(mode)
		if err != nil {
			return nil, err
		}
		typed := func(key uint64) any {
			for _, s := range list {
				entries, _ := schemas[fmt.Sprintf("0x%04X", s&0xFFFF)].(Object)
				if value, ok := entries[fmt.Sprintf("0x%04X", key)]; ok {
					return value
				}
			}
			return nil
		}
		// a team's keys are typed by any schema that has them when the mode's do not (a hero's: Total Mayhem's 0x2538
		// is a float of the heroes' schemas, which the mode does not list), in schema order
		teamTyped := func(key uint64) any {
			if value := typed(key); value != nil {
				return value
			}
			for _, name := range schemaNames {
				entries, _ := schemas[name].(Object)
				if value, ok := entries[fmt.Sprintf("0x%04X", key)]; ok {
					return value
				}
			}
			return nil
		}
		teams, teamRules := Object{}, Object{}
		for _, t := range v.list(inner, "m_teams") {
			team := asInstance(t)
			if team == nil {
				continue
			}
			number := 0
			if n := v.instance(team, "m_team"); n != nil {
				number = int(v.number(n, "m_team", 0))
			}
			teams[fmt.Sprintf("%d", number)] = int(v.number(team, stuname.M_numMembers, 0))
			rule := Object{}
			if heroes := v.instance(team, teamHeroes); heroes != nil && heroes.Class != nil {
				rule["heroes"] = Object{"class": heroes.Class.Name, "list": identifiers(v.refList(heroes, heroList))}
				skins := Object{}
				for _, theme := range v.refList(heroes, "m_forcedSkins") {
					hero, err := themeHero(theme)
					if err != nil {
						return nil, fmt.Errorf("game ruleset %016X team %d: %w", g, number, err)
					}
					key, value := guidText(hero), guidText(theme)
					if before, ok := skins[key]; ok && before != value {
						return nil, fmt.Errorf("game ruleset %016X team %d has conflicting skins for hero %016X", g, number, hero)
					}
					skins[key] = value
				}
				if len(skins) > 0 {
					rule["skins"] = skins
				}
			}
			if values := v.modePairs(team, stuname.M_allHeroBodyVars, teamTyped); len(values) > 0 {
				rule["values"] = values
			}
			body := Object{}
			for _, b := range v.list(team, "m_bodyVars") {
				entry := asInstance(b)
				if entry == nil {
					continue
				}
				hero := v.instance(entry, "m_hero")
				if hero == nil || v.ref(hero, "m_hero") == 0 {
					continue
				}
				if values := v.modePairs(entry, "m_vars", teamTyped); len(values) > 0 {
					body[guidText(v.ref(hero, "m_hero"))] = values
				}
			}
			if len(body) > 0 {
				rule["bodyVars"] = body
			}
			if len(rule) > 0 {
				teamRules[fmt.Sprintf("%d", number)] = rule
			}
		}
		record := Object{
			"mode": guidText(mode), "teams": teams, "values": v.modePairs(inner, stuname.M_masterVars, typed),
			"values2": v.modePairs(inner, stuname.M_globalAdminVars, typed),
		}
		if len(teamRules) > 0 {
			record["teamRules"] = teamRules
		}
		rulesets[guidText(g)] = record
	}
	cards, difficulty := Object{}, Object{}
	cardGUIDs := src.OfType(StoredType(queueCardType))
	sort.Slice(cardGUIDs, func(i, j int) bool { return cardGUIDs[i] < cardGUIDs[j] })
	for _, g := range cardGUIDs {
		doc, err := m.decode(src, g)
		if err != nil {
			return nil, fmt.Errorf("queue card %016X: %w", g, err)
		}
		if len(doc.Instances) == 0 {
			continue
		}
		v, card := m.newView(doc), doc.Instances[0]
		var list []any
		for _, r := range v.refList(card, "m_rulesets") {
			list = append(list, guidText(r))
		}
		if len(list) > 0 {
			cards[guidText(g)] = list
		}
		if id := v.ref(card, "m_difficultyID"); id != 0 {
			difficulty[guidText(g)] = guidText(id)
		}
	}
	return Object{"rulesets": rulesets, "cards": cards, "cardDifficulty": difficulty}, nil
}
