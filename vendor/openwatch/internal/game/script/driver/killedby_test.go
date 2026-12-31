// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// TestBodyWorldKilledBy: STUConfigVarGetKiller answers the entity credited with a dead entity's death, the null
// entity for a living one, and no value for one without a health component or without the match's combat.
func TestBodyWorldKilledBy(t *testing.T) {
	t.Parallel()
	w := &BodyWorld{}
	if _, ok := w.Fact(expr.KilledByClass, 0x202, expr.Config{}, nil); ok {
		t.Fatal("answered without the combat")
	}
	w.KilledBy = func(entity uint32) (uint32, bool, bool) {
		switch entity {
		case 0x202:
			return 0x100, true, true
		case 0x303:
			return 0x100, false, true
		}
		return 0, false, false
	}
	if v, ok := w.Fact(expr.KilledByClass, 0x202, expr.Config{}, nil); !ok || v != (expr.Entity{ID: 0x100}) {
		t.Fatalf("dead: %v %v", v, ok)
	}
	if v, ok := w.Fact(expr.KilledByClass, 0x303, expr.Config{}, nil); !ok || v != (expr.Entity{}) {
		t.Fatalf("alive: %v %v, want the null entity", v, ok)
	}
	if _, ok := w.Fact(expr.KilledByClass, 0x404, expr.Config{}, nil); ok {
		t.Fatal("no health component answered")
	}
}
