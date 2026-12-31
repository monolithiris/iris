// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// The schema's entity variables are the entity's initial state, not a change: the client writes the same values at its
// component start, so a seeded variable carries no told stamp (a first-frame run that reads it
// is the client's own prediction, not a told one) and the component's told frame stays unset, while the value is there.
// Catches: the seed going through Set, which stamps the variable told outside a run (noteChange) and makes the owner's first
// frame treat the client's own schema values as the server's word.
func TestSeededSchemaVariablesAreInitialStateNotTold(t *testing.T) {
	t.Parallel()
	c := NewComponent(Config{Names: &expr.Names{}})
	c.Frame = 7
	c.SeedEntityVars([]VarValue{{Scope: expr.EntityScope, ID: 0x1A55, Value: expr.F32(0.85)}, {Scope: expr.EntityScope, ID: 0x2A, Value: 0}})
	v := c.EntityVar(0x1A55, false)
	if v == nil || !expr.Same(v.Value(), expr.F32(0.85)) {
		t.Fatalf("0x1A55 is %v, want 0.85", v)
	}
	if v.toldAt != 0 || c.toldFrame != 0 {
		t.Fatalf("the seed is told (variable stamp %d, component told frame %d): want initial state", v.toldAt, c.toldFrame)
	}
	if w := c.EntityVar(0x2A, false); w == nil || w.Value() != 0 {
		t.Fatalf("0x2A is %v, want the int 0", w)
	}
	// the same values through Set are a told change: what the seed must not be
	d := NewComponent(Config{Names: &expr.Names{}})
	d.Set(0x1A55, expr.F32(0.85))
	if d.EntityVar(0x1A55, false).toldAt == 0 {
		t.Fatal("Set outside a run no longer stamps told: the contrast this test draws is gone")
	}
}
