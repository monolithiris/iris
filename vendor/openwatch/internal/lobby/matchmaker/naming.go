// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"openwatch/internal/catalog"
	"openwatch/internal/guid"
)

// plainName is a name as names are compared: without white space and letter case.
func plainName(name string) string {
	return strings.Map(func(c rune) rune {
		if unicode.IsSpace(c) {
			return -1
		}
		return unicode.ToLower(c)
	}, name)
}

// typedGUID reads what a person typed as a GUID; text that reads as one is never tried as a name.
func typedGUID(text string) (uint64, bool) {
	g, err := guid.Parse(strings.TrimSpace(text))
	return g, err == nil
}

// goesBy says whether the text is the name. An empty text names nothing, not even what has no name.
func goesBy(name, text string) bool {
	wanted := plainName(text)
	return wanted != "" && plainName(name) == wanted
}

func noCard(text string) error { return fmt.Errorf("no queue card has the GUID %q", text) }

// sharedName is the refusal of a name that several things have, with their GUIDs to choose from.
func sharedName(text, things string, hits []uint64) error {
	list := make([]string, len(hits))
	for i, g := range hits {
		list[i] = guid.Format(g)
	}
	return fmt.Errorf("%q is the name of %d %s: give the GUID of one of them (%s)", text, len(hits), things, strings.Join(list, ", "))
}

// FindCard is the queue card that a text names: by its GUID, or by its name without regard to letter case and spaces.
func (m *Matchmaker) FindCard(text string) (uint64, error) {
	if card, ok := typedGUID(text); ok {
		if _, known := m.rules[card]; !known {
			return 0, noCard(text)
		}
		return card, nil
	}
	var hits []uint64
	for card, r := range m.rules {
		if goesBy(r.Name, text) {
			hits = append(hits, card)
		}
	}
	slices.Sort(hits)
	switch len(hits) {
	case 0:
		return 0, fmt.Errorf("no queue card is called %q", text)
	case 1:
		return hits[0], nil
	}
	return 0, sharedName(text, "queue cards", hits)
}

// FindMap is the map that a text names: by its GUID, whether or not it can be played, or by its whole name without regard to letter
// case and spaces. A name that several maps have means the one the game plays, when that is one alone.
func (m *Matchmaker) FindMap(text string) (uint64, error) {
	if g, ok := typedGUID(text); ok {
		if _, known := m.maps.Name(g); !known {
			return 0, fmt.Errorf("no map has the GUID %q", text)
		}
		return g, nil
	}
	var hits []uint64
	for _, c := range m.maps.Catalog() {
		if g, err := guid.Parse(c.GUID); err == nil && goesBy(c.Name, text) {
			hits = append(hits, g)
		}
	}
	kept := catalog.PlayedOnly(hits, m.isPlayed)
	switch {
	case len(kept) == 0:
		return 0, fmt.Errorf("no map is called %q: openwatch admin maps lists the maps", text)
	case len(kept) == 1:
		return kept[0], nil
	case len(kept) < len(hits):
		return 0, sharedName(text, "maps that the game plays in some mode, and of others that it does not", kept)
	}
	return 0, sharedName(text, "maps", kept)
}

// FindModeOf is the mode of the card that a text names: by its GUID, or by its name without regard to letter case and spaces.
func (m *Matchmaker) FindModeOf(card uint64, text string) (uint64, error) {
	rules, ok := m.rules[card]
	if !ok {
		return 0, noCard(guid.Format(card))
	}
	if mode, ok := typedGUID(text); ok {
		if !rules.hasMode(mode) {
			return 0, fmt.Errorf("%s does not have the mode %s", nameOr(rules.Name), named(m.maps.ModeName(mode), mode))
		}
		return mode, nil
	}
	var hits []uint64
	for _, r := range rules.modes() {
		if goesBy(r.ModeName, text) {
			hits = append(hits, r.Mode)
		}
	}
	switch len(hits) {
	case 0:
		return 0, fmt.Errorf("%s has no mode called %q: openwatch admin card shows the modes of a card", nameOr(rules.Name), text)
	case 1:
		return hits[0], nil
	}
	return 0, sharedName(text, "modes of "+nameOr(rules.Name), hits)
}
