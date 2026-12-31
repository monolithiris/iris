// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"cmp"
	"slices"
	"strings"

	"openwatch/internal/catalog"
	"openwatch/internal/guid"
)

// The rows of the admin surface's listings. Their JSON is read by the command line and by add-ons.

// Pair is a map and a mode of a card, and whether the card plays it.
type Pair struct {
	Map        string `json:"map"`
	MapName    string `json:"map_name"`
	Mode       string `json:"mode"`
	ModeName   string `json:"mode_name"`
	On         bool   `json:"on"`
	Unplayable bool   `json:"unplayable,omitempty"` // a choice that is on but that the card cannot play, with the reason in Why
	Why        string `json:"why,omitempty"`
}

// ModeInfo is a mode of a card with the number of maps the card can play in it.
type ModeInfo struct {
	Mode       string `json:"mode"`
	Name       string `json:"name"`
	FreeForAll bool   `json:"free_for_all"`
	TeamSizes  []int  `json:"team_sizes"` // players of each team; free for all: one number, all players
	Pairs      int    `json:"pairs"`
	Why        string `json:"-"` // why there is no map; empty when there is one
}

// CardChoice is a queue card with the operator's settings and how many of its pairs of a map and a mode are on.
type CardChoice struct {
	Card           string `json:"card"`
	Name           string `json:"name"`
	PlayersToStart int    `json:"players_to_start"`
	FillRunning    bool   `json:"fill_running"`
	PairsOn        int    `json:"pairs_on"`
	Pairs          int    `json:"pairs"`
	Changed        bool   `json:"changed"` // the operator chose maps or modes for it
}

// MapMode is a mode the game plays a map in.
type MapMode struct {
	Mode string `json:"mode"`
	Name string `json:"name"`
}

// CardRef names a card.
type CardRef struct {
	Card string `json:"card"`
	Name string `json:"name"`
}

// MapCard is a card that can play a map, and whether it does now.
type MapCard struct {
	Card string `json:"card"`
	Name string `json:"name"`
	On   bool   `json:"on"`
}

// cardsByName are the cards in the order of the listings: by name, then by GUID.
func (m *Matchmaker) cardsByName() []uint64 {
	cards := make([]uint64, 0, len(m.rules))
	for card := range m.rules {
		cards = append(cards, card)
	}
	slices.SortFunc(cards, func(a, b uint64) int {
		return cmp.Or(strings.Compare(plainName(m.rules[a].Name), plainName(m.rules[b].Name)), cmp.Compare(a, b))
	})
	return cards
}

// Cards are all queue cards, sorted by name.
func (m *Matchmaker) Cards() []CardChoice {
	out := make([]CardChoice, 0, len(m.rules))
	for _, card := range m.cardsByName() {
		row, _ := m.Card(card)
		out = append(out, row)
	}
	return out
}

// Card is one queue card, false when the data does not know it.
func (m *Matchmaker) Card(card uint64) (CardChoice, bool) {
	rules, ok := m.rules[card]
	if !ok {
		return CardChoice{}, false
	}
	own, playable := m.Mode(card), m.playable(card)
	return CardChoice{
		Card: guid.Format(card), Name: rules.Name, PlayersToStart: own.PlayersToStart, FillRunning: own.FillRunning,
		PairsOn: countPairs(switchedOn(playable, rules.switches(own.Pairs))), Pairs: countPairs(playable), Changed: len(own.Pairs) > 0,
	}, true
}

func countPairs(maps []MapRules) int {
	n := 0
	for _, item := range maps {
		n += len(item.Modes)
	}
	return n
}

// Pairs are the maps and modes the card can be given, each on or off, and after them the operator's choices that it cannot play.
func (m *Matchmaker) Pairs(card uint64) []Pair {
	out := []Pair{}
	rules, ok := m.rules[card]
	if !ok {
		return out
	}
	choices, playable := m.Mode(card).Pairs, m.playable(card)
	on := rules.switches(choices)
	for _, item := range playable {
		name, _ := m.maps.Name(item.Map)
		for _, mode := range item.Modes {
			out = append(out, Pair{Map: guid.Format(item.Map), MapName: name, Mode: guid.Format(mode), ModeName: m.ModeLabel(card, mode), On: on(item.Map, mode)})
		}
	}
	for _, k := range unplayable(playable, choices) {
		name, _ := m.maps.Name(k.mapGUID)
		row := Pair{Map: guid.Format(k.mapGUID), MapName: name, Mode: modeText(k.mode), ModeName: "every mode", On: true, Unplayable: true,
			Why: m.whyNot(rules, k.mapGUID, k.mode)}
		if k.mode != 0 {
			row.ModeName = cmp.Or(rules.modeName(k.mode), m.maps.ModeName(k.mode), row.Mode)
		}
		out = append(out, row)
	}
	return out
}

// CardModes are the card's modes in the order of its rulesets.
func (m *Matchmaker) CardModes(card uint64) []ModeInfo {
	out := []ModeInfo{}
	playable := m.playable(card)
	for _, r := range m.rules[card].modes() {
		row := ModeInfo{Mode: guid.Format(r.Mode), Name: m.ModeLabel(card, r.Mode), FreeForAll: r.FreeForAll, TeamSizes: append([]int{}, r.TeamSizes...)}
		for _, item := range playable {
			if slices.Contains(item.Modes, r.Mode) {
				row.Pairs++
			}
		}
		if row.Pairs == 0 {
			row.Why = cmp.Or(m.maps.WhyNotHosted(r.Mode, r.ModeName, r.FreeForAll, r.TeamSizes),
				"there are maps that could host the mode, but none of them is one the game plays in it")
		}
		out = append(out, row)
	}
	return out
}

// Competitive says whether the data marks the card as competitive.
func (m *Matchmaker) Competitive(card uint64) bool { return m.rules[card].Competitive }

// ModeLabel is the card's name for the mode, or the mode's GUID.
func (m *Matchmaker) ModeLabel(card, mode uint64) string {
	return cmp.Or(m.rules[card].modeName(mode), guid.Format(mode))
}

// CardName is the card's name, or its GUID when the data has none.
func (m *Matchmaker) CardName(card uint64) string {
	return cmp.Or(m.rules[card].Name, guid.Format(card))
}

// MapName is the map's name, false when the client's map list does not have it.
func (m *Matchmaker) MapName(g uint64) (string, bool) { return m.maps.Name(g) }

// MapChoices are all maps of the player's install, also those that no match takes place on.
func (m *Matchmaker) MapChoices() []catalog.MapChoice { return m.maps.Catalog() }

// MapModes are the modes the game plays the map in, its main mode first; none for a map that no match takes place on.
func (m *Matchmaker) MapModes(mapGUID uint64) []MapMode {
	out := []MapMode{}
	for _, mode := range m.maps.Modes(mapGUID) {
		if slices.Contains(m.played[mapGUID], mode) {
			out = append(out, MapMode{Mode: guid.Format(mode), Name: cmp.Or(m.maps.ModeName(mode), guid.Format(mode))})
		}
	}
	return out
}

// MapCards are, for each map, the cards that can play it in some mode, sorted by name.
func (m *Matchmaker) MapCards() map[uint64][]MapCard {
	out := map[uint64][]MapCard{}
	for _, card := range m.cardsByName() {
		rules := m.rules[card]
		on := rules.switches(m.Mode(card).Pairs)
		for _, item := range m.playable(card) {
			out[item.Map] = append(out[item.Map], MapCard{Card: guid.Format(card), Name: rules.Name,
				On: slices.ContainsFunc(item.Modes, func(mode uint64) bool { return on(item.Map, mode) })})
		}
	}
	return out
}

// CannotPlay are the cards that can host the map in none of their modes, sorted by name: with the map forced they play their own maps.
func (m *Matchmaker) CannotPlay(mapGUID uint64) []CardRef {
	out := []CardRef{}
	for _, card := range m.cardsByName() {
		if rules := m.rules[card]; len(m.mapChoices([]MapRules{{Map: mapGUID}}, rules.Rulesets)) == 0 {
			out = append(out, CardRef{Card: guid.Format(card), Name: rules.Name})
		}
	}
	return out
}
