// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/script/expr"
)

// TestOnlyAVolleyWithTheAccuracyFlagCountsItsShots reads real volleys: Tracer's Pulse Pistols (graph 0x16 n12) set m_countsTowardsAccuracy
// and count for the
// weapon accuracy; Soldier: 76's Helix rockets (0x254 n38) too; Tracer's thrown Pulse Bomb (0x34 n1) does not. Fails while every
// volley's shots are counted.
func TestOnlyAVolleyWithTheAccuracyFlagCountsItsShots(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	never := func(any) expr.Value { t.Fatal("a constant flag was evaluated"); return nil }
	for _, c := range []struct {
		name       string
		index, pos int
		counts     bool
	}{
		{"Pulse Pistols", 0x16, 12, true},
		{"Pulse Bomb", 0x34, 1, false},
		{"Helix", 0x254, 38, true},
	} {
		g := store.Graph(c.index)
		if g == nil {
			t.Fatalf("no graph 0x%X", c.index)
		}
		found := false
		for _, n := range g.Nodes {
			if n.Pos != c.pos {
				continue
			}
			if n.Class != "STUStatescriptStateWeaponVolley" {
				t.Fatalf("graph 0x%X n%d is %s", c.index, c.pos, n.Class)
			}
			found = true
			if got := accuracyFlag(n, never); got != c.counts {
				t.Errorf("%s: counts for accuracy %v, want %v", c.name, got, c.counts)
			}
		}
		if !found {
			t.Fatalf("graph 0x%X has no n%d", c.index, c.pos)
		}
	}
}
