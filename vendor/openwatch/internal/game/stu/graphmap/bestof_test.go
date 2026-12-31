// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

// The install's stored bests pair with the totals the kb's table (kb/stat-research/stat-names-174-all.tsv) names them the best
// of: the hero ability bests of event 67 by their name, Solo Kills - Most in Game 0x...36B of event 0 with Solo Kills 0x...2D of
// event 2, and of the ten Damage Blocked totals the one of the best's hero. A best of no total (Kill Streak - Best, Multikill -
// Best, an arcade's score) has none.
func TestTheInstallsBestsPairWithTheirTotals(t *testing.T) {
	t.Parallel()
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	stats, _ := graphmap.NewMapper(reg).Stats(gamedatatest.Source(t))
	bestOf := func(g string) any {
		rec, _ := stats[g].(graphmap.Object)
		return rec["best_of"]
	}
	for best, total := range map[string]string{
		"0x0860000000000235": "0x0860000000000236", // Helix Rocket Kills - Most in Game, Helix Rocket Kills (event 67)
		"0x0860000000000227": "0x0860000000000225", // Damage Blocked - Most in Game, hero 0x...68's Damage Blocked
		"0x0860000000000406": "0x0860000000000404", // Players Saved - Most in Game, the 0x...404 that lists its heroes
		"0x08600000000003E7": "0x08600000000003E6", // Self Healing - Most in Game (not 0x...5EB, one hero's)
		"0x086000000000036B": "0x086000000000002D", // Solo Kills - Most in Game (event 0), Solo Kills (event 2)
		"0x0860000000000022": "0x086000000000001F", // Eliminations - Most in Life, Eliminations (event 1)
		"0x08600000000001E3": "0x08600000000001BF", // All Damage Done - Most in Game, the lifetime total (not 0x...232)
		"0x086000000000026E": "0x086000000000026D", // Most Players Saved in a Game, hero 0x...04's Players Saved
	} {
		if got := bestOf(best); got != total {
			t.Errorf("best %s is the best of %v, want %s", best, got, total)
		}
	}
	for _, none := range []string{"0x0860000000000223", "0x0860000000000346", "0x08600000000001BB"} {
		if got := bestOf(none); got != nil {
			t.Errorf("best %s is the best of %v, want none", none, got)
		}
	}
	pairs := 0
	for _, rec := range stats {
		if rec.(graphmap.Object)["best_of"] != nil {
			pairs++
		}
	}
	if pairs != 139 {
		t.Errorf("%d bests pair, want 139 (MEASURED, build 104319)", pairs)
	}
}
