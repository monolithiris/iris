// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package combat

import (
	"testing"

	"openwatch/internal/game/script/scripttest"
)

// Catches: bodies whose parts never break: 0xE75's AIHitReactions names a part damage group (labels 0x1F and 0x07, 110 health, the
// reaction 0x26C8) the engine has to run, and nothing read it.
func TestABodysPartDamageGroupIsReadFromItsGraph(t *testing.T) {
	var groups []partGroup
	for _, n := range scripttest.Graphs(t).Graph(0xE75).Nodes {
		if n.Class == hitReactionsClass {
			groups = parsePartGroups(n.Fields[fieldPartGroups])
		}
	}
	if len(groups) != 1 {
		t.Fatalf("%d groups, want 1", len(groups))
	}
	g := groups[0]
	if g.health != 110 || g.react&0xFFFF != 0x26C8 || len(g.labels) != 2 || len(g.always) != 2 || len(g.scalars) != 2 {
		t.Fatalf("group %+v", g)
	}
	if got := g.wear(g.labels[0], 5, nil); got != 5 {
		t.Errorf("a hit on the group's part wears %v, want 5", got)
	}
	if got := g.wear(1, 5, nil); got != 0 {
		t.Errorf("a hit on another part wears %v, want 0", got)
	}
	var always uint64
	for tag := range g.scalars {
		always = tag
	}
	if got := g.wear(1, 5, []uint64{always}); got != 500 {
		t.Errorf("an always-tag hit elsewhere wears %v, want 500 (scalar 100)", got)
	}
}
