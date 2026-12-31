// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: STUConfigVarGetCGLogicNonPlayerEntity in a made entity's world not giving a player entity's body
// (component 44: its controlled body), or settling an entity the match does not know (expr answers it with the id itself).
func TestAMadeEntityWorldRedirectsAPlayerToItsBody(t *testing.T) {
	t.Parallel()
	w := &entityWorld{set: &Set{cfg: Config{Host: s14FactsHost{}}}}
	if v, ok := w.Fact(expr.EntityRedirectClass, 0xA0000100, nil, nil); !ok || v != (expr.Entity{ID: 0xA0000120}) {
		t.Errorf("a player's entity: %#v %v, want its controlled body A0000120", v, ok)
	}
	if v, ok := w.Fact(expr.EntityRedirectClass, 0xBEEF, nil, nil); ok {
		t.Errorf("an entity the match does not know settled: %#v", v)
	}
}
