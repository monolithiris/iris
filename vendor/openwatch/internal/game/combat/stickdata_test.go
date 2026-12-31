// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/graph"
)

// TestOnlyAVolleyWithAStickBlockSticks reads real volleys: Soldier: 76's Helix rocket (graph 0x254 n38, projectile 0x72C)
// has a null stick block and never sticks; the volleys of projectiles 0x45 (graph 0x34 n1) and 0x108B (graph 0x5E6 n40),
// the two that stick in the golden scenes, carry one. Fails if a null block is taken for a block (the client's spawn record
// +0x98 is null then, /).
func TestOnlyAVolleyWithAStickBlockSticks(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	volley := func(index, pos int) *graph.Node {
		g := store.Graph(index)
		if g == nil {
			t.Fatalf("no graph 0x%X", index)
		}
		for _, n := range g.Nodes {
			if n.Pos == pos {
				if n.Class != "STUStatescriptStateWeaponVolley" {
					t.Fatalf("graph 0x%X n%d is %s, not a volley", index, pos, n.Class)
				}
				return n
			}
		}
		t.Fatalf("graph 0x%X has no n%d", index, pos)
		return nil
	}
	for _, c := range []struct {
		name       string
		index, pos int
		sticks     bool
	}{
		{"Helix 0x72C", 0x254, 38, false},
		{"projectile 0x45", 0x34, 1, true},
		{"projectile 0x108B", 0x5E6, 40, true},
	} {
		if _, ok := stickBlock(volley(c.index, c.pos)); ok != c.sticks {
			t.Errorf("%s: stick block %v, want %v", c.name, ok, c.sticks)
		}
	}
}
