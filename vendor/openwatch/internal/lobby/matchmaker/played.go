// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"openwatch/internal/catalog"
	"openwatch/internal/guid"
)

// playedModes are the modes the game plays each map in, in ascending order: those a queue card's data gives the map, and for an event
// variant those of its base maps as well. The headers of the maps do not tell: they also list modes for menu scenes and for other maps
// on which no match takes place.
func playedModes(rules map[uint64]QueueRules, swaps []catalog.MapSwap) map[uint64][]uint64 {
	played := map[uint64][]uint64{}
	for _, r := range rules {
		for _, item := range r.Maps {
			played[item.Map] = append(played[item.Map], item.Modes...)
			if len(item.Modes) == 0 {
				for _, rs := range r.Rulesets {
					played[item.Map] = append(played[item.Map], rs.Mode)
				}
			}
		}
	}
	// Collected apart, so that a variant hands nothing on to a variant of its own, whatever the order of the swaps.
	variants := map[uint64][]uint64{}
	for _, s := range swaps {
		variants[s.Variant] = append(variants[s.Variant], played[s.Base]...)
	}
	for g, modes := range variants {
		played[g] = append(played[g], modes...)
	}
	for g, modes := range played {
		slices.Sort(modes)
		played[g] = slices.Compact(modes)
	}
	return played
}

// isPlayed says whether the game plays the map in any mode.
func (m *Matchmaker) isPlayed(mapGUID uint64) bool { return len(m.played[mapGUID]) > 0 }

// allows says whether the entry has the map in the mode; one without modes has it in every mode.
func (r MapRules) allows(mode uint64) bool {
	return len(r.Modes) == 0 || slices.Contains(r.Modes, mode)
}

// modes are the card's rulesets, with the first alone of several that have the same mode.
func (r QueueRules) modes() []Ruleset {
	var out []Ruleset
	for _, rs := range r.Rulesets {
		if !slices.ContainsFunc(out, func(o Ruleset) bool { return o.Mode == rs.Mode }) {
			out = append(out, rs)
		}
	}
	return out
}

func (r QueueRules) hasMode(mode uint64) bool {
	return slices.ContainsFunc(r.Rulesets, func(rs Ruleset) bool { return rs.Mode == mode })
}

// modeName is the card's own name for the mode, empty when it has none.
func (r QueueRules) modeName(mode uint64) string {
	for _, rs := range r.Rulesets {
		if rs.Mode == mode {
			return rs.ModeName
		}
	}
	return ""
}

// playable are the maps the card can be given, in the catalog's order, each with the modes it can have there in the order of the card's
// rulesets. Nothing it follows from changes while the server runs, and it reads the spawn points of every map it tries, so the list is
// made once and kept: nobody may change it. It takes no lock, as its callers hold the state lock, m.mu, both or neither.
func (m *Matchmaker) playable(card uint64) []MapRules {
	if kept, ok := m.fitting.Load(card); ok {
		return kept.([]MapRules)
	}
	rules, known := m.rules[card]
	if !known {
		return nil
	}
	var out []MapRules
	for _, c := range m.maps.Catalog() {
		g, err := guid.Parse(c.GUID)
		if err != nil || g == catalog.PracticeRange.MapGUID {
			continue
		}
		var modes []uint64
		for _, fit := range m.mapChoices([]MapRules{{Map: g}}, rules.modes()) {
			modes = append(modes, fit.ruleset.Mode)
		}
		if len(modes) > 0 {
			out = append(out, MapRules{g, modes})
		}
	}
	m.fitting.Store(card, out)
	return out
}

// named is a thing as messages name it: by its name and GUID, or by the GUID alone.
func named(name string, g uint64) string {
	if name == "" {
		return guid.Format(g)
	}
	return fmt.Sprintf("%s (%s)", name, guid.Format(g))
}

func (m *Matchmaker) namedMap(mapGUID uint64) string {
	name, _ := m.maps.Name(mapGUID)
	return named(name, mapGUID)
}

// whyNot says why a card with these rules cannot play the map in the mode, or in any mode (0). A forced map has no rules and no mode.
func (m *Matchmaker) whyNot(rules QueueRules, mapGUID, mode uint64) string {
	played := m.played[mapGUID]
	names := make([]string, len(played))
	for i, p := range played {
		names[i] = cmp.Or(rules.modeName(p), m.maps.ModeName(p), guid.Format(p))
	}
	modes := strings.Join(names, ", ")
	switch {
	case len(played) == 0:
		return "no match takes place there, as on a background of the main menu, a place to wait or to train, a map that only custom games " +
			"offer, or a seasonal version whose event this server does not have"
	case mode != 0 && !slices.Contains(played, mode):
		return "the game does not play the map in that mode, only in " + modes
	case mode != 0 && !rules.hasMode(mode):
		return "the card does not have that mode"
	case mode == 0 && !slices.ContainsFunc(played, rules.hasMode):
		return "the card has none of the modes the map is played in, which are " + modes
	case !slices.ContainsFunc(m.maps.Catalog(), func(c catalog.MapChoice) bool { return c.GUID == guid.Format(mapGUID) }):
		return "the installed game does not hold the map"
	}
	return "the map has no spawn points for such a match, or the loading of its mode waits for a script that the server does not run"
}

// cannotPlay is the refusal of a map, in a mode or in any (0), for the card with these rules.
func (m *Matchmaker) cannotPlay(rules QueueRules, mapGUID, mode uint64) error {
	in := ""
	if mode != 0 {
		in = " in " + named(cmp.Or(rules.modeName(mode), m.maps.ModeName(mode)), mode)
	}
	return fmt.Errorf("%s cannot play %s%s: %s", nameOr(rules.Name), m.namedMap(mapGUID), in, m.whyNot(rules, mapGUID, mode))
}
