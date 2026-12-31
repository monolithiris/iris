// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: STUConfigVarGetCGLogicNonPlayerEntity in a body's world not giving a player entity's body (component 44,
// as STUConfigVarGetEntityGameModeParticipantPossessable), or settling an entity without the component or one the match does not know (expr answers those with the
// id itself).
func TestBodyWorldEntityRedirectIsComponent44sBody(t *testing.T) {
	t.Parallel()
	w := &BodyWorld{body: 0x10, Filter: 0x40001, FilterFacts: func(e uint32) (EntityFacts, bool) {
		switch e {
		case 0x20:
			return EntityFacts{Player: true, Pawn: 0x30, Controlled: 0x40}, true
		case 0x21:
			return EntityFacts{Player: true, Pawn: 0x31}, true
		case 0x50:
			return EntityFacts{}, true
		}
		return EntityFacts{}, false
	}}
	for _, c := range []struct {
		entity uint32
		want   expr.Value
	}{{0x20, expr.Entity{ID: 0x40}}, {0x21, expr.Entity{ID: 0x31}}} {
		if v, ok := w.Fact(expr.EntityRedirectClass, c.entity, nil, nil); !ok || v != c.want {
			t.Errorf("entity %X: %#v %v, want %#v", c.entity, v, ok, c.want)
		}
	}
	for _, e := range []uint32{0x50, 0x99} {
		if v, ok := w.Fact(expr.EntityRedirectClass, e, nil, nil); ok {
			t.Errorf("entity %X settled: %#v", e, v)
		}
	}
}
