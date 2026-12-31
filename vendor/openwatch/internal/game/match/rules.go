// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"openwatch/internal/catalog"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/rulesets"
)

// playedRules applies the chosen ruleset over the mode's values and returns the match's ruleset table.
func playedRules(deps *Deps, m catalog.GameMap, card uint64) (map[int]expr.Value, *rulesets.Table, rulesets.Premade) {
	values := map[int]expr.Value{}
	if deps.Graphs == nil {
		return nil, nil, rulesets.Premade{}
	}
	if mode, ok := deps.Graphs.Mode(m.ModeGUID); ok {
		for key, value := range mode.Values {
			values[key] = value
		}
	}
	p, selected := deps.Graphs.Premade().ByGUID(m.PremadeRuleset, m.ModeGUID)
	if !selected {
		p, _ = deps.Graphs.Premade().Of(card, m.ModeGUID)
	}
	for key, value := range p.Values {
		values[key] = value
	}
	for key, value := range deps.Settings.Rules {
		values[key] = value
	}
	if len(values) == 0 {
		return nil, deps.Graphs.Rulesets(), p
	}
	return values, deps.Graphs.Rulesets().With(m.ModeGUID, values), p
}

// teamRuleOf is the player's team's own rules in the card's premade ruleset (Premade.TeamRules; a free-for-all's is team 0).
func (m *Match) teamRuleOf(p *Player) (rulesets.TeamRule, bool) {
	number := p.team
	if m.maps.FreeForAll {
		number = 0
	}
	rule, ok := m.teamRules[number]
	return rule, ok
}

// rulesFor is the ruleset table of the player's graphs: the match's, with its team's values and its hero's over them
// (rulesets.Table.WithTeam).
func (m *Match) rulesFor(p *Player) *rulesets.Table {
	rule, ok := m.teamRuleOf(p)
	if !ok {
		return m.rulesTable
	}
	table := m.rulesTable
	if table == nil && m.deps.Graphs != nil {
		table = m.deps.Graphs.Rulesets()
	}
	return table.WithTeam(m.maps.ModeGUID, rule)
}
