// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/scripttest"
)

// TestPrepareTextPreparesOnce: an English export ties its headings with other client locales (localeOptions holds more
// than one), and a rule nothing binds is skipped in every one of them. The locale is picked by the names it translates
// before the one prepare. Catches: a prepare (parse and compile) per tied locale while any rule stays unbound, under the
// lobby's session lock.
func TestPrepareTextPreparesOnce(t *testing.T) {
	store := gamedatatest.Graphs(t)
	cat, err := LoadCatalogue(store)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	prepares := 0
	defer func(was func(*Catalogue, *graph.Store, *Names, *expr.Names, *Script) (*NativeScript, error)) {
		prepareParsed = was
	}(prepareParsed)
	prepareParsed = func(c *Catalogue, s *graph.Store, n *Names, vn *expr.Names, script *Script) (*NativeScript, error) {
		prepares++
		return prepareParsedText(c, s, n, vn, script)
	}
	for _, c := range []struct {
		name, text string
		skipped    int
	}{
		{"unbindable rule", `rule("Valid") { event { Ongoing - Global; } actions { Global.A = 2; } }
rule("Unsupported") { event { Ongoing - Global; } actions { Global.B = OpenWatch Unknown Function(); } }`, 1},
		{"localized value under shared headings", `rule("Selector") { event { Ongoing - Global; } actions { Set Global Variable(A, Hero(Soldado: 76)); } }`, 0},
	} {
		parsed, err := names.ParseText(c.text)
		if err != nil {
			t.Fatal(err)
		}
		if len(parsed.localeOptions()) < 2 {
			t.Fatalf("%s: locales %v, want a tie for the test to mean anything", c.name, parsed.localeOptions())
		}
		prepares = 0
		program, err := PrepareText(cat, store, names, scripttest.Names(), c.text)
		if err != nil {
			t.Fatal(err)
		}
		if prepares != 1 || len(program.Prepared.Skipped) != c.skipped {
			t.Errorf("%s: %d prepares, skipped %v; want 1 prepare and %d skipped", c.name, prepares, program.Prepared.Skipped, c.skipped)
		}
	}
}
