// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
)

// Catches (PR #382 review): the first text import whose keywords several locales share read every candidate locale's name
// tables in pickLocale under the lobby's lock. WarmLocales, which WorkshopSource.Warm runs in the background at the server's
// start, builds them all first, and a later import finds them built.
func TestWarmLocalesBuildsEveryLocalesNames(t *testing.T) {
	store := gamedatatest.Graphs(t)
	cat, err := LoadCatalogue(store)
	if err != nil {
		t.Fatal(err)
	}
	names, err := cat.LoadNames(gamedatatest.Source(t))
	if err != nil {
		t.Fatal(err)
	}
	names.WarmLocales(cat, store)
	for _, locale := range textLocales[1:] {
		load := names.locales.loaded[locale]
		if load == nil || load.aliases == nil && load.err == nil {
			t.Fatalf("%s's names are not built after WarmLocales", locale)
		}
		if load.err != nil {
			t.Errorf("%s: %v", locale, load.err)
		}
	}
}
