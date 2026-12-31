// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// criterionWorld keeps the identifiers its graphs hold, by entity.
type criterionWorld struct {
	runtime.BaseWorld
	held map[uint32]map[uint64]int
}

func (w *criterionWorld) HoldCriterion(entity uint32, identifier uint64, key *runtime.State, on bool) {
	if w.held[entity] == nil {
		w.held[entity] = map[uint64]int{}
	}
	if on {
		w.held[entity][identifier]++
	} else {
		w.held[entity][identifier]--
	}
}

// The held criterion holds its identifier for its entity while it is on and lets go at its end (0x004B pos 26: 0x202F).
func TestTheHeldCriterionHoldsItsIdentifierWhileOn(t *testing.T) {
	t.Parallel()
	w := &criterionWorld{held: map[uint32]map[uint64]int{}}
	c, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateCriteria,
		`, "m_identifier": {"$": "STUConfigVarIdentifier", "m_identifier": "0x0D8000000000202F"}, "m_targets": {"$": "STUConfigVarGetOwner"}`))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if got := w.held[victim][guidname.IdentifierCriterionFiring]; got != 1 {
		t.Fatalf("held %d times while on, want 1 (all: %v)", got, w.held)
	}
	inst.State(0).End(true)
	if got := w.held[victim][guidname.IdentifierCriterionFiring]; got != 0 {
		t.Errorf("held %d times after the end, want 0", got)
	}
}
