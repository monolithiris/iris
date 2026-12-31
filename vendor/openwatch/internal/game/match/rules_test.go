// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"encoding/json"
	"testing"

	"openwatch/internal/accounts"
	"openwatch/internal/catalog"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/server"
	"openwatch/internal/gamehost"
)

// A match plays its mode with the mode record's values, its queue card's ruleset over them and a custom game's over that, and
// every graph's GetGameRulesetValue answers them for the mode (an Assault card that sets Competitive Rules 0x2548; the
// mode's own 0x4504).
func TestAMatchPlaysItsModeWithItsCardsRulesetOverTheModesOwn(t *testing.T) {
	t.Parallel()
	const assault, card = guidname.ModeAssault, 0x0630000000000005
	store, err := graph.Parse([]byte(`{"graphs": [], "bodies": {}, "records": {},
		"rulesets": {"schemas": {"0x0006": {"0x2548": false, "0x2598": 1, "0x2295": 3}}, "heroes": {}, "modes": {"0x0230000000000014": [6]}},
		"modes": {"0x0230000000000014": {"graph": -1, "type": 0, "teams": [], "values": {"0x4504": 1, "0x2598": 2}, "values2": {}}},
		"gameRulesets": {"rulesets": {"0x0FD000000000002B": {"mode": "0x0230000000000014", "teams": {"0": 6, "1": 6},
			"values": {"0x2548": true, "0x2598": 4}, "values2": {}}}, "cards": {"0x0630000000000005": ["0x0FD000000000002B"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	deps := &Deps{Graphs: store, Settings: Settings{Rules: map[int]expr.Value{0x2295: 5}}}
	values, table, _ := playedRules(deps, catalog.GameMap{ModeGUID: assault}, card)
	for key, want := range map[int]expr.Value{0x4504: 1, 0x2548: true, 0x2598: 4, 0x2295: 5} {
		if got := values[key]; got != want {
			t.Errorf("the match's value of %#x: %v, want %v", key, got, want)
		}
		if got := table.Default(key, 0, assault); got != want {
			t.Errorf("GetGameRulesetValue of %#x for the mode: %v, want %v", key, got, want)
		}
	}
	if got := table.Default(0x2548, 0, guidname.ModeEscort); got != nil {
		t.Errorf("another mode's 0x2548 (it lists no schema): %v, want none of the match's", got)
	}
	if values, _, _ := playedRules(deps, catalog.GameMap{ModeGUID: assault}, 0); values[0x2548] != nil || values[0x2598] != 2 {
		t.Errorf("with no card: %v, want the mode's own and no ruleset's", values)
	}
}

func TestAWaitingRoomUsesItsPremadeRulesWithoutAQueueCard(t *testing.T) {
	t.Parallel()
	var spec gamehost.MapSpec
	if err := json.Unmarshal([]byte(`{
		"map_guid": 576460752303423579, "mode_guid": 157625986957967390,
		"mode_name": "Deathmatch", "free_for_all": true, "team_sizes": [8, 0],
		"rules_card": 445856363109679365
	}`), &spec); err != nil {
		t.Fatal(err)
	}
	made, err := NewFactory(testDeps(t)).NewMatch(spec, 0, func(server.Player) {})
	if err != nil {
		t.Fatal(err)
	}
	m := made.(*Match)
	if card, ruleset := m.Card(), m.setupRuleset(); card != 0 || ruleset != 0x0FD00000000000F1 {
		t.Errorf("card %#x, ruleset %#x; want no queue and the Deathmatch waiting room ruleset", card, ruleset)
	}
	if score, clock := m.rules[0x2295], m.rules[0x2C23]; score != 9999 || clock != 9999 {
		t.Errorf("score %v, clock %v; want warm-up limits of 9999", score, clock)
	}
	// The results name the rules card, by which the lobby turns the endorsements off as the card does.
	if r := m.result(&Player{account: 1}, accounts.Win); r.Card != 0 || r.RulesCard != spec.RulesCard {
		t.Errorf("the result's card %#x, rules card %#x; want none and %#x", r.Card, r.RulesCard, spec.RulesCard)
	}
}

func TestACustomModeUsesTheSelectedPremadeRuleset(t *testing.T) {
	t.Parallel()
	const preset = 0x0FD00000000000F1
	spec := gamehost.MapSpec{
		MapGUID: guidname.MapKingsRow, ModeGUID: guidname.ModeDeathmatch, ModeName: "Custom Game",
		Custom: true, FreeForAll: true, TeamSizes: [2]int{8, 0},
		ModeRules: []gamehost.HeroSetting{{ID: 0x2295, Kind: gamehost.SettingInt, Bits: 20}},
	}
	if err := json.Unmarshal([]byte(`{"premade_ruleset":1139410705724735729}`), &spec); err != nil {
		t.Fatal(err)
	}
	made, err := NewFactory(testDeps(t)).NewMatch(spec, 0, func(server.Player) {})
	if err != nil {
		t.Fatal(err)
	}
	m := made.(*Match)
	if card, ruleset := m.Card(), m.setupRuleset(); card != 0 || ruleset != preset {
		t.Errorf("card %#x, setup ruleset %#x; want no card and ruleset %#x", card, ruleset, preset)
	}
	if score, minutes := m.rules[0x2295], m.rules[0x2C23]; score != 20 || minutes != 9999 {
		t.Errorf("score %v, clock %v; want the editor's 20 over the preset's clock of 9999", score, minutes)
	}
	if rule := m.teamRules[0]; rule.HeroClass != "STUGameModeAvailableHeroesAll" {
		t.Errorf("FFA hero list class %q, want the selected ruleset's native team 4", rule.HeroClass)
	}

	const mayhem = 0x0FD0000000000037
	spec = gamehost.MapSpec{
		MapGUID: guidname.MapKingsRow, ModeGUID: guidname.ModeHybrid, ModeName: "Custom Game",
		Custom: true, TeamSizes: [2]int{6, 6}, PremadeRuleset: mayhem,
	}
	spec.HeroSettings[1].General = []gamehost.HeroSetting{floatSetting(healthKey, 3)}
	made, err = NewFactory(testDeps(t)).NewMatch(spec, 0, func(server.Player) {})
	if err != nil {
		t.Fatal(err)
	}
	m = made.(*Match)
	const hero = guidname.HeroReaper
	for team, want := range []float64{2, 3} {
		if got := m.rulesFor(&Player{team: team}).Default(healthKey, hero, spec.ModeGUID); got != want {
			t.Errorf("Total Mayhem team %d health multiplier %v, want %v", team, got, want)
		}
	}
}

// A queue card's ruleset sets values for each of its teams and for one hero of a team (STUGameRulesetTeam m_allHeroBodyVars and
// m_bodyVars), and a team's own hero list (m_availableHeroes). The install's Total Mayhem ruleset 0x0FD...37 (mode 0x...16):
// both teams 0x2538 0.25, 0x253C 1.5, 0x2537 2, and D.Va's (0x02E...13B) 0x2540 0.667; the hero-limited ruleset 0x0FD...106
// (mode 0x...20): one team of 3 that plays hero 0x02E...79 only (STUGameModeAvailableHeroesSpecific).
func TestACardsRulesetTeamSetsItsOwnValuesHeroValuesAndHeroList(t *testing.T) {
	t.Parallel()
	const mayhem, limited, card, card2 = guidname.ModeHybrid, guidname.ModeLucioball, 0x0630000000000077, guidname.CardCompetitiveDeathmatchSeason1
	const dva, other = guidname.HeroAna, guidname.HeroReaper
	store, err := graph.Parse([]byte(`{"graphs": [], "bodies": {}, "records": {},
		"rulesets": {"schemas": {"0x0006": {"0x2537": {"float": 1}, "0x2540": {"float": 1}}}, "heroes": {}, "modes": {"0x0230000000000016": [6]}},
		"modes": {},
		"gameRulesets": {"rulesets": {
			"0x0FD0000000000037": {"mode": "0x0230000000000016", "teams": {"0": 6, "1": 6}, "values": {}, "values2": {},
				"teamRules": {"0": {"values": {"0x2538": {"float": 0.25}, "0x253C": {"float": 1.5}, "0x2537": {"float": 2}},
					"bodyVars": {"0x02E000000000013B": {"0x2540": {"float": 0.667}}}}}},
			"0x0FD0000000000106": {"mode": "0x0230000000000020", "teams": {"0": 3}, "values": {}, "values2": {},
				"teamRules": {"0": {"heroes": {"class": "STUGameModeAvailableHeroesSpecific", "list": ["0x02E0000000000079"]}}}}},
			"cards": {"0x0630000000000077": ["0x0FD0000000000037"], "0x0630000000000078": ["0x0FD0000000000106"]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	deps := &Deps{Graphs: store}
	m := &Match{deps: deps}
	m.maps.ModeGUID = mayhem
	_, table, p := playedRules(deps, catalog.GameMap{ModeGUID: mayhem}, card)
	m.rulesTable = table
	m.teamRules = p.TeamRules
	table = m.rulesFor(&Player{team: 0})
	for key, want := range map[int]expr.Value{0x2537: 2.0, 0x2538: 0.25, 0x253C: 1.5} {
		if got := table.Default(key, other, mayhem); got != want {
			t.Errorf("team 0's %#x: %v, want the team's %v", key, got, want)
		}
	}
	if got := table.Default(0x2540, dva, mayhem); got != 0.667 {
		t.Errorf("D.Va's 0x2540: %v, want the team's value for her, 0.667", got)
	}
	if got := table.Default(0x2540, other, mayhem); got != 1.0 {
		t.Errorf("another hero's 0x2540: %v, want the schema's 1", got)
	}
	if got := m.rulesFor(&Player{team: 1}).Default(0x2537, other, mayhem); got != 1.0 {
		t.Errorf("team 1 (no rule in this test): %v, want the schema's 1", got)
	}
	p2, _ := store.Premade().Of(card2, limited)
	rule := p2.TeamRules[0]
	list := graph.HeroList{Class: rule.HeroClass, Heroes: rule.Heroes}
	if !list.Allows(guidname.HeroLucio) || list.Allows(other) {
		t.Errorf("hero-limited team list %+v: want hero 0x79 only", rule)
	}
}
