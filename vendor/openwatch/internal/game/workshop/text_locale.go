// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"fmt"
	"strconv"
	"strings"
)

// The .0DE assets name the headings of the editor's text export.
var textHeadings = [...]struct {
	asset uint64
	word  string
}{
	{0x0DE000000000C7B4, "rule"},
	{0x0DE000000000C7B5, "event"},
	{0x0DE000000000C7B6, "conditions"},
	{0x0DE000000000C7B7, "actions"},
	{0x0DE000000000C7B8, "disabled"},
	{0x0DE000000000EB73, "variables"},
	{0x0DE000000000EB74, "global"},
	{0x0DE000000000EB75, "player"},
	{0x0DE000000000FFFA, "subroutines"},
	{0x0DE0000000010030, "settings"},
	{0x0DE0000000012971, "extensions"},
	{0x0DE00000000113B7, "workshop"},
	{0x0DE000000001006E, "main"},
	{0x0DE0000000010031, "lobby"},
	{0x0DE0000000010044, "modes"},
	{0x0DE0000000010046, "heroes"},
}

var textLocales = [...]string{
	"enUS", "deDE", "esES", "esMX", "frFR", "itIT", "jaJP", "koKR", "plPL", "ptBR", "ruRU", "zhCN", "zhTW",
}

type textKeyword struct {
	canonical string
	locales   uint16
}

type textDialect struct {
	all, slot string
}

type textGrammar struct {
	keywords map[string]textKeyword
	dialects [len(textLocales)]textDialect
	loaded   uint16
}

var englishTextGrammar = newTextGrammar(nil)

func newTextGrammar(source localizedOpener) *textGrammar {
	g := &textGrammar{keywords: make(map[string]textKeyword), loaded: 1}
	g.dialects[0] = textDialect{all: "All", slot: "Slot "}
	for _, heading := range textHeadings {
		g.add(heading.word, heading.word, 0)
	}
	if source == nil {
		return g
	}
	for i := 1; i < len(textLocales); i++ {
		locale := textLocales[i]
		read := func(asset uint64) string {
			raw, _ := source.OpenLocalized(asset, locale)
			return ReadString(raw)
		}
		rule := textHeadings[0]
		word := read(rule.asset)
		if word == "" {
			continue
		}
		g.loaded |= 1 << i
		g.add(word, rule.word, i)
		for _, heading := range textHeadings[1:] {
			g.add(read(heading.asset), heading.word, i)
		}
		// 7804 is the unfiltered player or team. C231 formats the player's slot.
		slot, suffix, ok := strings.Cut(read(0x0DE000000000C231), "%1$s")
		if !ok || suffix != "" {
			slot = ""
		}
		g.dialects[i] = textDialect{all: read(0x0DE0000000007804), slot: slot}
	}
	return g
}

func (g *textGrammar) add(word, canonical string, locale int) {
	key := nameAliasKey(word)
	if key == "" {
		return
	}
	k := g.keywords[key]
	k.canonical = canonical
	k.locales |= 1 << locale
	g.keywords[key] = k
}

// WarmTextGrammar loads the installed Workshop text headings once.
func (n *Names) WarmTextGrammar() { n.textGrammar() }

func (n *Names) textGrammar() *textGrammar {
	if n == nil || n.locales == nil {
		return englishTextGrammar
	}
	loc := n.locales
	loc.grammarOnce.Do(func() {
		loc.grammar, loc.englishOnly = englishTextGrammar, true // when the read panics: Do runs once
		open, _ := loc.source.(localizedOpener)
		loc.grammar, loc.englishOnly = newTextGrammar(open), false
	})
	return loc.grammar
}

// textError says with an error of a text's parse that the server knows no language but English, when it could not read them: a Spanish
// export's own words would read as the player's mistake. It is asked after textGrammar.
func (n *Names) textError(err error) error {
	if err != nil && n != nil && n.locales != nil && n.locales.englishOnly {
		return fmt.Errorf("%w (the server could not read the Workshop's languages from the game and understands English text only)", err)
	}
	return err
}

type textLocale struct {
	grammar *textGrammar
	scores  [len(textLocales)]int
}

func (l *textLocale) keyword(word string) string {
	k, ok := l.grammar.keywords[nameAliasKey(word)]
	if !ok {
		return word
	}
	for i := range textLocales {
		if k.locales&(1<<i) != 0 {
			l.scores[i]++
		}
	}
	return k.canonical
}

func (l *textLocale) filters(event []string) {
	if len(event) < 3 {
		return
	}
	for i, dialect := range l.grammar.dialects {
		for _, label := range event[1:3] {
			if dialect.all != "" && strings.EqualFold(label, dialect.all) ||
				slotFilter(label, dialect.slot) != label {
				l.scores[i]++
			}
		}
	}
}

func slotFilter(label, prefix string) string {
	if prefix != "" {
		if slot, ok := strings.CutPrefix(label, prefix); ok {
			if number, err := strconv.Atoi(slot); err == nil {
				return "Slot " + strconv.Itoa(number)
			}
		}
	}
	return label
}

func (l *textLocale) best() (int, uint16) {
	best, mask := 0, uint16(0)
	for i, score := range l.scores {
		if l.grammar.loaded&(1<<i) == 0 {
			continue
		}
		if score > l.scores[best] {
			best, mask = i, 0
		}
		if score == l.scores[best] {
			mask |= 1 << i
		}
	}
	return best, mask
}

// A script can use headings shared by several client languages.
func (s *Script) localeOptions() []int {
	options := []int{s.locale}
	for i := range textLocales {
		if i != s.locale && s.localeMask&(1<<i) != 0 {
			options = append(options, i)
		}
	}
	return options
}
