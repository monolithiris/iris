// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"slices"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/runtime"
)

// An identifier holds for an entity while any state holds it, and for the speaker's body and its player's own entity both.
func TestAHeldCriterionHoldsWhileAnyStateHoldsIt(t *testing.T) {
	t.Parallel()
	h := heldCriteria{}
	a, b := &runtime.State{}, &runtime.State{}
	h.hold(1, guidname.IdentifierCriterionFiring, a, true)
	h.hold(1, guidname.IdentifierCriterionFiring, b, true)
	h.hold(2, guidname.IdentifierCriterion2841, a, true)
	h.hold(1, guidname.IdentifierCriterionFiring, a, false)
	if got := h.of(1, 2); !slices.Equal(got, []uint64{guidname.IdentifierCriterionFiring, guidname.IdentifierCriterion2841}) {
		t.Errorf("held for the body and its player: %#x", got)
	}
	h.hold(1, guidname.IdentifierCriterionFiring, b, false)
	if got := h.of(1); len(got) != 0 {
		t.Errorf("held after both states let go: %#x", got)
	}
}
