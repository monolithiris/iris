// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap

import "testing"

// A stat's name text has its plural choices rendered as the plural, as the kb's table has the names (make_stat_names.py).
func TestAStatNameTakesThePlural(t *testing.T) {
	for raw, want := range map[string]string{
		"|Rpl %1$s:Elimination:Eliminations; - Most in Life":  "Eliminations - Most in Life",
		"Final |Rpl %1$s:Blow:Blows;":                         "Final Blows",
		"Turret |Rpl %1$s:Damage:Damage; Done - Most in Game": "Turret Damage Done - Most in Game",
		"Time Played": "Time Played",
	} {
		if got := statName(raw); got != want {
			t.Errorf("statName(%q) = %q, want %q", raw, got, want)
		}
	}
}

// A best pairs with the lifetime total of its name, of its event, then of its heroes; none when two totals stay alike.
func TestABestPairsWithTheTotalOfItsName(t *testing.T) {
	stats := []namedStat{
		{guid: 1, event: 2, frame: 3, name: "Solo Kills"},
		{guid: 2, event: 0, update: 1, frame: 2, name: "Solo Kills - Most in Game"}, // another event: the name's only total
		{guid: 3, event: 5, frame: 3, name: "All Damage Done"},
		{guid: 4, event: 5, frame: 2, name: "All Damage Done"}, // one game's input, no lifetime total
		{guid: 5, event: 5, update: 1, frame: 1, name: "All Damage Done - Most in Life"},
		{guid: 6, event: 67, frame: 3, name: "Damage Blocked", heroes: []uint64{10}},
		{guid: 7, event: 67, frame: 3, name: "Damage Blocked", heroes: []uint64{11}},
		{guid: 8, event: 67, update: 1, frame: 2, name: "Damage Blocked - Most in Game", heroes: []uint64{11}},
		{guid: 9, event: 67, frame: 3, name: "Self Healing", heroes: []uint64{10, 11, 12}},
		{guid: 10, event: 67, frame: 3, name: "Self Healing", heroes: []uint64{12}},
		{guid: 11, event: 67, update: 1, frame: 2, name: "Self Healing - Most in Game", heroes: []uint64{11, 12}},
		{guid: 12, event: 67, frame: 3, name: "Melee Kills", heroes: []uint64{9}},
		{guid: 13, event: 67, frame: 3, name: "Melee Kills", heroes: []uint64{9}},
		{guid: 14, event: 67, update: 1, frame: 2, name: "Melee Kills - Most in Game", heroes: []uint64{9}},
		{guid: 15, event: 1, update: 1, frame: 1, name: "Kill Streak - Best"},
		{guid: 17, event: 67, frame: 3, name: "Players Saved"},
		{guid: 18, event: 67, update: 1, frame: 2, name: "Most Players Saved in a Game"},
		{guid: 16, event: 67, op: 1, update: 1, frame: 2, name: "Damage Blocked - Best in Game", heroes: []uint64{11}},
	}
	got := bestSources(stats)
	want := map[uint64]uint64{2: 1, 5: 3, 8: 7, 11: 9, 18: 17}
	if len(got) != len(want) {
		t.Fatalf("pairs %v, want %v", got, want)
	}
	for best, total := range want {
		if got[best] != total {
			t.Errorf("best %d pairs with %d, want %d", best, got[best], total)
		}
	}
}
