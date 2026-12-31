// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// flagWorld is a world that knows the filter flags of its entities.
type flagWorld struct {
	runtime.BaseWorld
	flags map[uint32]uint32
}

func (w *flagWorld) WithFlags(mask uint32) []uint32 { return nil }
func (w *flagWorld) FlagsOf(entity uint32) uint32   { return w.flags[entity] }

// A list a graph keeps (a TrackTargets of the bodies of the match) passes the filter's masks as the client's own test does: the
// second mask names the kinds ALL of which an entity must carry, the third the kinds none of which it may carry. After
// commit 3e2fe804 (nodes/entity_masks_test.go TestAKeptListPassesTheFiltersKindMasks), unchanged.
func TestAKeptListPassesTheFiltersKindMasks(t *testing.T) {
	t.Parallel()
	const team0, team1, hero, other = 0x800000, 0x1000000, 1, 0x10
	world := &flagWorld{flags: map[uint32]uint32{1: hero | team0, 2: hero | team1, 3: hero | team0 | other, 4: 0}}
	all := expr.Array{expr.Entity{ID: 1}, expr.Entity{ID: 2}, expr.Entity{ID: 3}, expr.Entity{ID: 4}}
	num := func(v int) json.Number { return json.Number(strconv.Itoa(v)) }
	for _, c := range []struct {
		name   string
		filter data.Object
		want   []uint32
	}{
		{"any kind, team 0 required", data.Object{stuname.M_acceptBitmask: num(0x3FFFFFFF), stuname.M_requiresBitmask: num(team0)}, []uint32{1, 3}},
		{"any kind, team 1 required", data.Object{stuname.M_acceptBitmask: num(0x3FFFFFFF), stuname.M_requiresBitmask: num(team1)}, []uint32{2}},
		{"team 0, kind 0x10 refused", data.Object{stuname.M_acceptBitmask: num(0x3FFFFFFF), stuname.M_requiresBitmask: num(team0), stuname.M_rejectBitmask: num(other)}, []uint32{1}},
		{"no masks", data.Object{}, []uint32{1, 2, 3, 4}},
	} {
		if got := expr.Entities(passingMasks(world, 0, c.filter, slices.Clone(all))); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
