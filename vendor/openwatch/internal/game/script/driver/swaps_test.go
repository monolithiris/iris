// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/graph"
)

// swaps is a mode's graph tables: one graph replaced and graphs added to one definition.
type swaps struct {
	replace map[int]int
	added   map[uint64][]int
}

func (s swaps) Replacement(index int) int {
	if r, ok := s.replace[index]; ok {
		return r
	}
	return index
}

func (s swaps) Added(definition uint64) []int { return s.added[definition] }

// A body made while the mode holds a graph table runs the replacement in its graph's slot and the graphs added to its
// definition after its own (the arcade modes' STUStatescriptStateManageScripts).
func TestABodyRunsTheGraphsTheModesTableSwapsIn(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	plain := f.body(t, guidname.HeroSoldier76, entityID, start)
	record := plain.Record
	if len(record.Graphs) < 2 {
		t.Fatalf("the body's record has %d graphs", len(record.Graphs))
	}
	first, other := record.Graphs[0].Graph, record.Graphs[1].Graph
	b := f.body(t, guidname.HeroSoldier76, entityID, start, func(c *driver.Config) {
		c.Swaps = swaps{replace: map[int]int{first: other}, added: map[uint64][]int{record.GUID: {first}}}
	})
	if inst := b.Comp.Instance(1); inst == nil || inst.Graph.Index != other {
		t.Errorf("the first slot runs %v, want the replacement %04X", inst, other)
	}
	added := b.Comp.Instance(len(record.Graphs) + 1)
	if added == nil || added.Graph.Index != first {
		t.Errorf("the added slot runs %v, want the added graph %04X", added, first)
	}
	if b.Record.Graphs[0].Graph != first || graph.NoGraph == first {
		t.Errorf("the record changed: %v", b.Record.Graphs[0])
	}
}
