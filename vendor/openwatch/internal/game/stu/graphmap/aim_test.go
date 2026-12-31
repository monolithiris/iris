// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package graphmap_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/stu/graphmap"
	"openwatch/internal/game/stu/schema"
)

// Reinhardt's barrier hold (set 0x44, alias 0x73) carries a layer of two aim grids (STUAnimGameData_NodeAnimationPose2d): n5, 9 columns by 5 rows, and
// n7, 5 by 3; each grid's X reads the set's parameter 0x800000B6 (wrapped) and its Y 0x80000014 (clamped): the aim's pitch
// reaches the barrier's bone 0x8C through them (bs2). The reader keeps both grids.
func TestReinhardtsBarrierHoldCarriesAimGrids(t *testing.T) {
	t.Parallel()
	reg, err := schema.Builtin()
	if err != nil {
		t.Fatal(err)
	}
	src := gamedatatest.Source(t)
	sets, _ := graphmap.NewMapper(reg).BlendSets(src)
	s := sets["0x0040000000000044"]
	if s == nil {
		t.Fatal("no set 0x44")
	}
	var item int = -1
	for k, a := range s.Aliases {
		if a == guidname.AnimBarrierHoldAim {
			item = k
		}
	}
	if item < 0 {
		t.Fatal("set 0x44 does not answer 0x73")
	}
	tree := s.Items[item]
	for _, c := range []struct{ node, w, h int }{{5, 9, 5}, {7, 5, 3}} {
		a := tree.Nodes[c.node].Aim
		if a == nil || a.Columns != c.w || a.Rows != c.h {
			t.Fatalf("node %d is %+v, want a %dx%d aim grid", c.node, a, c.w, c.h)
		}
		param := func(input uint8) uint32 { return s.Params[tree.ParamSlots[input-1]] }
		if a.X.Input == 0 || a.Y.Input == 0 || param(a.X.Input) != 0x800000B6 || param(a.Y.Input) != 0x80000014 || !a.X.Wrap || !a.Y.Clamp {
			t.Fatalf("node %d drivers %+v %+v", c.node, a.X, a.Y)
		}
	}
}
