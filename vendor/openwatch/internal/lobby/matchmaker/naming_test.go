// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package matchmaker

import (
	"strings"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/guid"
)

func TestACardIsFoundByNameAndGUID(t *testing.T) {
	t.Parallel()
	m := withSwaps(t, Settings{})
	for _, text := range []string{"Quick Play", "quickplay", "QUICK PLAY", " Quick\tPlay ", "0x06300000000000ed", "6300000000000ED", " 0x06300000000000ED "} {
		if card, err := m.FindCard(text); err != nil || card != quickPlay {
			t.Errorf("%q is card %#x, %v; want Quick Play", text, card, err)
		}
	}
	if card, err := m.FindCard(guid.Format(namelessCard)); err != nil || card != namelessCard || m.CardName(card) != guid.Format(namelessCard) {
		t.Errorf("the card without a name: %#x, %v, named %q", card, err, m.CardName(card))
	}
	// ADMIN-PROTOCOL.md quotes this text
	for _, text := range []string{"no such card", "", "  "} {
		if card, err := m.FindCard(text); err == nil || card != 0 || err.Error() != `no queue card is called "`+text+`"` {
			t.Errorf("%q is card %#x, %v; want it refused as an unknown name", text, card, err)
		}
	}
	if _, err := m.FindCard("0x0630000000009999"); err == nil {
		t.Error("a GUID of no card is taken")
	}
	_, err := m.FindCard("elimination")
	if err == nil || strings.Count(err.Error(), "0x0630") != 3 || !strings.Contains(err.Error(), "3 queue cards") {
		t.Errorf("a name of three cards: %v, want a refusal with their GUIDs", err)
	}
}

// Catches: two maps of one name taken at random or refused although the game plays only one of them.
func TestAMapNameSharedByTwoMeansThePlayedOne(t *testing.T) {
	t.Parallel()
	install := partInstall{events: map[uint64]string{hanamuraWinter: "HANAMURA"}}
	both := []string{guid.Format(hanamura), guid.Format(hanamuraWinter)}
	refused := func(m *Matchmaker) {
		t.Helper()
		_, err := m.FindMap("hanamura")
		if err == nil || !strings.Contains(err.Error(), both[0]) || !strings.Contains(err.Error(), both[1]) {
			t.Errorf("%v, want a refusal with both GUIDs", err)
		}
	}
	one, _ := cardsOver(t, install, nil, Settings{})
	if g, err := one.FindMap("hanamura"); err != nil || g != hanamura {
		t.Errorf("%#x, %v; want the one the game plays", g, err)
	}
	two, _ := cardsOver(t, install, nil, Settings{MapSwaps: allSwaps(t)})
	refused(two)
	const unplayed = guidname.TypeMap | 0xD86 // a Kanezaka that no card plays
	three, _ := cardsOver(t, partInstall{events: map[uint64]string{hanamuraWinter: "HANAMURA", unplayed: "hanamura"}}, nil, Settings{MapSwaps: allSwaps(t)})
	refused(three)
	if _, err := three.FindMap("hanamura"); !strings.Contains(err.Error(), "2 maps that the game plays") || strings.Contains(err.Error(), guid.Format(unplayed)) {
		t.Errorf("%v, want the two played maps alone", err)
	}
	none, _ := cardsOver(t, install, map[uint64]QueueRules{1: {Rulesets: []Ruleset{DefaultRuleset()}}}, Settings{})
	refused(none)

	for text, want := range map[string]uint64{" king's  ROW ": guidname.TypeMap | 0xD4, guid.Format(numbaniVariant) + " ": numbaniVariant, "Practice Range": guidname.MapPracticeRange, "menu/paris": menuScene} {
		if g, err := two.FindMap(text); err != nil || g != want {
			t.Errorf("%q is map %#x, %v; want %#x", text, g, err, want)
		}
	}
	for _, text := range []string{"", " ", "hana", "0x0800000000009999"} {
		if g, err := two.FindMap(text); err == nil || g != 0 {
			t.Errorf("%q is map %#x", text, g)
		}
	}
}

func TestAModeIsFoundAmongThoseOfItsCard(t *testing.T) {
	t.Parallel()
	rules := twoModes()
	rules[2] = QueueRules{Name: "Same", Rulesets: []Ruleset{{Mode: modeSkirmish, ModeName: "Fight"}, {Mode: modeSkirmish, ModeName: "Fight"}, {Mode: modeAssault}}}
	rules[3] = QueueRules{Name: "Shared", Rulesets: []Ruleset{{Mode: modeSkirmish, ModeName: "Fight"}, {Mode: modeAssault, ModeName: "fight"}}}
	m, _ := cardsOver(t, headerInstall{}, rules, Settings{})
	for _, c := range []struct {
		card uint64
		text string
		want uint64
	}{
		{quickPlay, "ASSAULT", modeAssault}, {quickPlay, " 230000000000014 ", modeAssault}, {2, "fight", modeSkirmish}, {2, guid.Format(modeAssault), modeAssault},
	} {
		if mode, err := m.FindModeOf(c.card, c.text); err != nil || mode != c.want {
			t.Errorf("%q in card %#x is mode %#x, %v; want %#x", c.text, c.card, mode, err, c.want)
		}
	}
	for _, c := range []struct {
		card uint64
		text string
		want string
	}{
		{quickPlay, "Hybrid", "Two Modes"}, {quickPlay, guid.Format(modeHybrid), "Hybrid"}, {quickPlay, "", "Two Modes"}, {2, "", "Same"},
		{3, "Fight", guid.Format(modeSkirmish) + ", " + guid.Format(modeAssault)}, {77, "Assault", guid.Format(77)},
	} {
		if mode, err := m.FindModeOf(c.card, c.text); err == nil || mode != 0 || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q in card %#x is mode %#x, %v; want a refusal with %q", c.text, c.card, mode, err, c.want)
		}
	}
}
