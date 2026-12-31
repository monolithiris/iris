// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package app

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/stu/schema"
)

// Catches: a graph of one hero's body named after another hero or another ability, an ability named for a graph that
// references none of the hero's loadouts, or a graph several heroes load (0015) given one hero's name. The expected names
// are the install's (graphmap.Kit) and the graphs the code knows by their ability (Doomfist's slam 0B27, Tracer's Recall
// 001A, Reinhardt's Charge 007D).
func TestGraphNamesNameAGraphByItsHeroAndTheOneLoadoutItReferences(t *testing.T) {
	store := gamedatatest.Graphs(t)
	src := gamedatatest.Source(t)
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	n := newGraphNames(store)
	if name, ok := n.name(0xB27); !ok || name != "Doomfist" {
		t.Fatalf("before the kits: graph 0B27 = %q, %v; want the hero's name alone", name, ok)
	}
	kits := n.kitsOf(src, reg)
	n.kits.Store(&kits)
	for _, c := range []struct {
		graph int
		want  string
	}{
		{0xB27, "Doomfist: Seismic Slam"},
		{0x1A, "Tracer: Recall"},
		{0x7D, "Reinhardt: Charge"},
		{0x4B, ""}, // shared by every hero
	} {
		name, ok := n.name(c.graph)
		if c.want == "" {
			if ok {
				t.Errorf("graph %04X = %q, want no name", c.graph, name)
			}
			continue
		}
		if name != c.want {
			t.Errorf("graph %04X = %q, want %q", c.graph, name, c.want)
		}
	}
}
