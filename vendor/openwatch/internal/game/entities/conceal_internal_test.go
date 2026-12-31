// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/world"
)

type wordViewer struct {
	Viewer
	queued []*world.EntityUpdate
}

func (v *wordViewer) Slot() int                      { return 0 }
func (v *wordViewer) Ready() bool                    { return true }
func (v *wordViewer) Queue(u ...*world.EntityUpdate) { v.queued = append(v.queued, u...) }

// The word a client has changes with the state that hides the entity: once on and once off, and a client whose create is still on
// its way is told only after the create counts as seen.
func TestConcealingAMadeEntitySendsItsWordToTheClientsThatHaveIt(t *testing.T) {
	t.Parallel()
	e := &Entity{ID: 7}
	s := &Set{byID: map[uint32]*Entity{7: e}, list: []*Entity{e}, views: map[int]map[uint32]bool{0: {7: false}}}
	e.set = s
	viewer := &wordViewer{}
	viewers := []Viewer{viewer}
	key := &runtime.State{}
	if !s.Conceal(7, nodes.ConcealFromAll, key, true) {
		t.Fatal("the set refused its own entity")
	}
	if s.Conceal(8, nodes.ConcealFromAll, key, true) {
		t.Fatal("the set took an entity that is not its own")
	}
	if got := e.FilterWord(); got != ConcealAllBit {
		t.Fatalf("word %#x, want bit 9", got)
	}
	s.sendWords(viewers)
	if len(viewer.queued) != 0 {
		t.Fatalf("%d updates in the pass of the create", len(viewer.queued))
	}
	s.views[0][7] = true
	s.sendWords(viewers)
	s.sendWords(viewers)
	if len(viewer.queued) != 1 {
		t.Fatalf("%d updates once seen, want 1", len(viewer.queued))
	}
	s.Conceal(7, 0, key, false)
	if got := e.FilterWord(); got != 0 {
		t.Fatalf("word %#x after the state ended", got)
	}
	s.sendWords(viewers)
	if len(viewer.queued) != 2 {
		t.Fatalf("%d updates after the state ended, want 2", len(viewer.queued))
	}
}
