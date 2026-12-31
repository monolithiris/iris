// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

// Package rulesets has the GetGameRulesetValue defaults: the game ruleset schemas (.0C6) of 1.74 and which schemas
// each hero (.075) and game mode (.0C5) lists. Keys are the identifiers (.01C
// indexes) the graphs read, as entity variables (#10265e: the clip size scalar). A schema entry gives a bool, an
// int, a float or an enum choice (an identifier, type 4).
//
// graphmap makes the section "rulesets" from the install, gamedata keeps it with the graph data, and the runtime takes the table
// from graph.Store.Rulesets.
package rulesets

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"openwatch/internal/game/script/expr"
)

// Table is the ruleset defaults: the schemas (a key, the index of a .01C identifier, to its default), and the schemas that each hero
// and each game mode lists. These three do not change after Parse. A nil or zero Table has nothing.
type Table struct {
	schemas map[int]map[int]any
	heroes  map[uint64][]int
	modes   map[uint64][]int
	// played and values are the values a match plays its mode with (With): they win over the schemas' defaults for that
	// mode.
	played uint64
	values map[int]expr.Value
	// team and body are the values the player's team of the premade ruleset sets for its players and for each hero
	// (WithTeam): they win over values, a hero's over the team's.
	team map[int]expr.Value
	body map[uint64]map[int]expr.Value
}

// Default is the value the match plays the mode with for key (With), else the first default for key in the mode's schemas,
// then the hero's; nil when no schema has it.
func (t *Table) Default(key int, hero, mode uint64) expr.Value {
	if t == nil {
		return nil
	}
	if value, ok := t.Override(key, hero, mode); ok {
		return value
	}
	for _, list := range [][]int{t.modes[mode], t.heroes[hero]} {
		for _, schema := range list {
			if value, ok := t.schemas[schema][key]; ok {
				return value
			}
		}
	}
	return nil
}

// Override returns a played rule from the hero, team, or mode, ahead of the schema default.
func (t *Table) Override(key int, hero, mode uint64) (expr.Value, bool) {
	if t == nil || mode != t.played {
		return nil, false
	}
	if value, ok := t.body[hero][key]; ok {
		return value, true
	}
	if value, ok := t.team[key]; ok {
		return value, true
	}
	value, ok := t.values[key]
	return value, ok
}

// With is the table of a match that plays mode with values (the mode record's own, its queue card's ruleset over them, a
// custom game's over that): GetGameRulesetValue answers them for the mode, in every graph of the match. The table itself is not
// changed and the copy shares its schemas; nil values leave it as it is.
func (t *Table) With(mode uint64, values map[int]expr.Value) *Table {
	if t == nil || len(values) == 0 {
		return t
	}
	c := *t
	c.played, c.values = mode, values
	return &c
}

// WithTeam is the table of one player of a match that plays mode: GetGameRulesetValue answers the values its team of the queue
// card's ruleset sets (STUGameRulesetTeam m_allHeroBodyVars) and, for a body of a hero, those the team sets for that hero (m_bodyVars)
// over the match's. The client reaches a ruleset from the entity (: the entity's +0xd0 ruleset handle resolved by
// ), so its answer is the entity's and not the game's alone. HYPOTHESIS (layer order: the hero's over the team's over
// the game's, as the data nests them); refuted by a Total Mayhem body that reads 0x2537 at the game's value. A team that
// sets nothing leaves the table as it is.
func (t *Table) WithTeam(mode uint64, rule TeamRule) *Table {
	if t == nil || len(rule.Values) == 0 && len(rule.Body) == 0 {
		return t
	}
	c := *t
	if c.played != mode {
		c.played, c.values = mode, nil
	}
	c.team, c.body = rule.Values, rule.Body
	return &c
}

// BodyVars are the keys the player's team sets for its bodies (m_allHeroBodyVars) and for a body of hero (m_bodyVars, over
// the team's), in order, with the value each reads, when the table plays mode. The graphs read them as the body's entity
// variables (0033 n47..n50: IsValueSpecified of the body's #9529, Damage Dealt; ability graphs: ValueOrDefault of #9528, Ability
// Cooldown Time), not only through GetGameRulesetValue.
func (t *Table) BodyVars(hero, mode uint64) (keys []int, values map[int]expr.Value) {
	if t == nil || mode != t.played || len(t.team) == 0 && len(t.body[hero]) == 0 {
		return nil, nil
	}
	values = maps.Clone(t.team)
	if values == nil {
		values = map[int]expr.Value{}
	}
	maps.Copy(values, t.body[hero])
	return slices.Sorted(maps.Keys(values)), values
}

// Sizes are how many schemas, entries of all schemas, heroes and modes the table has.
func (t *Table) Sizes() (schemas, entries, heroes, modes int) {
	if t == nil {
		return 0, 0, 0, 0
	}
	for _, s := range t.schemas {
		entries += len(s)
	}
	return len(t.schemas), entries, len(t.heroes), len(t.modes)
}

// Keys are every key some schema has (the variables GetGameRulesetValue answers), in no order.
func (t *Table) Keys() []int {
	if t == nil {
		return nil
	}
	seen := map[int]bool{}
	var out []int
	for _, s := range t.schemas {
		for key := range s {
			if !seen[key] {
				seen[key] = true
				out = append(out, key)
			}
		}
	}
	return out
}

// Parse reads the "rulesets" section: "schemas" (by schema number, then by key), and "heroes" and "modes" (by GUID, the numbers of
// the schemas each lists). Schema numbers and keys are hex text. A value is a bool, an int, {"asset": GUID} for the choice of an
// enum, or {"float": x}, which keeps a float apart from an int.
func Parse(raw []byte) (*Table, error) {
	var file struct {
		Schemas map[string]map[string]json.RawMessage `json:"schemas"`
		Heroes  map[string][]int                      `json:"heroes"`
		Modes   map[string][]int                      `json:"modes"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("rulesets: %w", err)
	}
	t := &Table{schemas: map[int]map[int]any{}, heroes: map[uint64][]int{}, modes: map[uint64][]int{}}
	for id, entries := range file.Schemas {
		schema, err := strconv.ParseUint(id, 0, 16)
		if err != nil {
			return nil, fmt.Errorf("rulesets: schema %q: %w", id, err)
		}
		t.schemas[int(schema)] = map[int]any{}
		for key, raw := range entries {
			k, err := strconv.ParseUint(key, 0, 32)
			if err != nil {
				return nil, fmt.Errorf("rulesets: key %q of schema %s: %w", key, id, err)
			}
			value, err := parseDefault(raw)
			if err != nil {
				return nil, fmt.Errorf("rulesets: key %s of schema %s: %w", key, id, err)
			}
			t.schemas[int(schema)][int(k)] = value
		}
	}
	for dst, src := range map[*map[uint64][]int]map[string][]int{&t.heroes: file.Heroes, &t.modes: file.Modes} {
		for guid, schemas := range src {
			id, err := strconv.ParseUint(guid, 0, 64)
			if err != nil {
				return nil, fmt.Errorf("rulesets: guid %q: %w", guid, err)
			}
			(*dst)[id] = schemas
		}
	}
	return t, nil
}

// ParseValue is a value in the form of a schema's default, which the mode records' values have too.
func ParseValue(raw []byte) (expr.Value, error) { return parseDefault(raw) }

// parseDefault is a default in one of the forms Parse names.
func parseDefault(raw json.RawMessage) (any, error) {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, err
	}
	switch x := v.(type) {
	case bool:
		return x, nil
	case float64:
		if n := int(x); float64(n) == x {
			return n, nil
		}
	case map[string]any:
		if f, ok := x["float"].(float64); ok && len(x) == 1 {
			return f, nil
		}
		if text, ok := x["asset"].(string); ok && len(x) == 1 {
			guid, err := strconv.ParseUint(text, 0, 64)
			if err != nil {
				return nil, err
			}
			return expr.Asset{GUID: guid}, nil
		}
	}
	return nil, fmt.Errorf("a value of no known form: %s", raw)
}
