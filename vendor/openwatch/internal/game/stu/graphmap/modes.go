// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import (
	"fmt"
	"sort"

	"openwatch/internal/game/stu"
	"openwatch/internal/game/stu/stuname"
)

// The game mode record (STUGameMode, file type 0x0C5) fields the server reads.
const (
	modeGraph  = stuname.M_masterScript                  // the mode's own graph
	modeVars   = stuname.M_masterVars                    // the ruleset values it sets (STUGameModeVarValuePair)
	modeVars2  = stuname.M_globalAdminVars               // a second list of such pairs, empty in every 1.74 mode
	pairKey    = stuname.M_globalVar                     // a pair's key: the ruleset identifier
	pairValue  = "m_value"                               // a number (STUGameModeValueBool, STUGameModeValueInt) or an identifier (STUGameModeValueEnum)
	modeTeams  = "m_teams"                               // STUGameModeTeam
	modeLayers = stuname.M_mapLayerActivationIdentifiers // a map's placeable with an identifier is in the mode only when this list has it
	modeType   = "m_gameModeType"                        // the mode's kind (0 PvP rounds, 1 control-like, 2 free for all, 3 practice/arcade, 4)
	teamNumber = "m_team"                                // a team entry's team (4: free for all)
	teamCtl    = "m_controllerScript"                    // the team's controller graph (hero select, spawning, respawn)
	teamBody   = "m_bodyScript"                          // the graph every body of the team runs besides its hero's own
	teamHeroes = "m_availableHeroes"                     // the heroes a team can play; the object's class says how its list counts
	heroList   = "m_heroes"                              // the list in that object
)

// modePairs are a mode's ruleset values as {key text: value}, a value typed by the schema entry of the key when one of the
// mode's schemas has it (a bool or a float entry takes the pair's number as that type; an enum entry takes its identifier).
func (v *view) modePairs(inst *stu.Instance, field string, typed func(key uint64) any) Object {
	out := Object{}
	for _, p := range v.list(inst, field) {
		pair, _ := p.(*stu.Instance)
		if pair == nil {
			continue
		}
		key := v.ref(pair, pairKey)
		if key == 0 {
			continue
		}
		value := v.instance(pair, pairValue)
		if value == nil {
			continue
		}
		var raw any
		if id := v.ref(value, pairValue); id != 0 {
			raw = Object{"asset": guidText(id)}
		} else {
			n := v.number(value, pairValue, 0)
			switch typed(key & 0xFFFFFFFF).(type) {
			case bool:
				raw = n != 0
			case Object:
				raw = Object{"float": n}
			default:
				raw = int64(n)
			}
		}
		out[fmt.Sprintf("0x%04X", key&0xFFFFFFFF)] = raw
	}
	return out
}

// Modes are the game modes (0C5) of the install, by GUID text: the graph of the mode's m_masterScript, its type, its ruleset values,
// and for each team the controller graph, the body graph and the heroes it can play ("heroes": the class of the m_availableHeroes
// object and its m_heroes; left out for a team without one). A graph is its index, -1 where the record names none.
func (m *Mapper) Modes(src Source, schemas Object) (Object, error) {
	out := Object{}
	guids := src.OfType(StoredType(0x0C5))
	sort.Slice(guids, func(i, j int) bool { return guids[i] < guids[j] })
	for _, g := range guids {
		doc, err := m.decode(src, g)
		if err != nil {
			return nil, fmt.Errorf("mode %016X: %w", g, err)
		}
		if len(doc.Instances) == 0 {
			continue
		}
		v := m.newView(doc)
		root := doc.Instances[0]
		index := func(inst *stu.Instance, name string) int {
			if ref := v.ref(inst, name); ref != 0 {
				return int(ref & guidIndexMask)
			}
			return -1
		}
		var teams []any
		for _, t := range v.list(root, modeTeams) {
			team, _ := t.(*stu.Instance)
			if team == nil {
				continue
			}
			entry := Object{
				"team": int(v.number(team, teamNumber, 0)), "controller": index(team, teamCtl), "body": index(team, teamBody),
			}
			if heroes := v.instance(team, teamHeroes); heroes != nil && heroes.Class != nil {
				entry["heroes"] = Object{"class": heroes.Class.Name, "list": identifiers(v.refList(heroes, heroList))}
			}
			teams = append(teams, entry)
		}
		typed := func(key uint64) any {
			for _, s := range v.refList(root, "m_gameRulesetSchemas") {
				entries, _ := schemas[fmt.Sprintf("0x%04X", s&0xFFFF)].(Object)
				if value, ok := entries[fmt.Sprintf("0x%04X", key)]; ok {
					return value
				}
			}
			return nil
		}
		out[guidText(g)] = Object{
			"graph": index(root, modeGraph), "type": int(v.number(root, modeType, 0)), "teams": teams,
			"values": v.modePairs(root, modeVars, typed), "values2": v.modePairs(root, modeVars2, typed),
			"identifiers": identifiers(v.refList(root, modeLayers)),
		}
	}
	return out, nil
}

// identifiers are GUIDs as the data writes a list of them: their texts in order, an empty list for none.
func identifiers(refs []uint64) []any {
	out := make([]any, 0, len(refs))
	for _, g := range refs {
		out = append(out, guidText(g))
	}
	return out
}
