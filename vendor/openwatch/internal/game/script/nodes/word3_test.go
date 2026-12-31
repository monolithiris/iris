// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"slices"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// maskWorld is a flagWorld whose own mask test (runtime.MaskTester) takes only the asker's enemies.
type maskWorld struct {
	flagWorld
	enemies map[[2]uint32]bool
}

func (w *maskWorld) PassesMasksOf(filter data.Object, asker, candidate uint32) (pass, settled bool) {
	return w.enemies[[2]uint32{asker, candidate}], true
}

// Catches (p110_word3): a list a graph keeps tested the filter's relations by the words alone with no asker and so kept every
// entity whatever the relation; the client's test is the graph's entity's, which the world answers with the shared
// test (runtime.MaskTester: the gate, the kinds and Entity_IsHostile).
func TestAKeptListAsksTheWorldsMaskTestForTheGraphsEntity(t *testing.T) {
	t.Parallel()
	const asker = 7
	w := &maskWorld{flagWorld: flagWorld{flags: map[uint32]uint32{1: 0x800001, 2: 0x1000001}}, enemies: map[[2]uint32]bool{{asker, 2}: true}}
	filter := data.Object{stuname.M_acceptBitmask: float64(1), stuname.M_requiresRelativeBitmask: float64(2)}
	all := expr.Array{expr.Entity{ID: 1}, expr.Entity{ID: 2}}
	if got := expr.Entities(passingMasks(w, asker, filter, slices.Clone(all))); !slices.Equal(got, []uint32{2}) {
		t.Errorf("enemies of entity %d: %v, want [2]", asker, got)
	}
	flags := &w.flagWorld
	if got := bodiesPassing(w, asker, flags, filter, []uint32{1, 2}); !slices.Equal(got, []uint32{2}) {
		t.Errorf("bodies, enemies of entity %d: %v, want [2]", asker, got)
	}
}
