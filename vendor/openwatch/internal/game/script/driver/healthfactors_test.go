// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// Catches: a body without the client's combat factors.: the statescript component's first update writes entity
// variables 0x317..0x31A (damage dealt/taken, healing dealt/taken) = 1.0 on every entity with health (component 0x33); the bot
// AI's gate 0x0C6F n31 "param(92).id(794) == 0.0" is false for them on the client and was true on the server (unset). The
// client holds its own, so the snapshots carry none of them.
func TestABodyHoldsTheClientsCombatFactors(t *testing.T) {
	t.Parallel()
	f := loadFixture(t)
	b := f.body(t, guidname.HeroSoldier76, entityID, start)
	for id := 0x317; id <= 0x31A; id++ {
		v := b.Comp.EntityVar(id, false)
		if v == nil {
			t.Fatalf("Soldier's entity variable %d (0x%X) is unset; the client's is 1.0", id, id)
		}
		if got, ok := v.Value().(float64); !ok || got != 1 {
			t.Fatalf("Soldier's entity variable 0x%X is %#v, want 1.0", id, v.Value())
		}
		if !b.NotSent(id) {
			t.Fatalf("entity variable 0x%X would be sent; the client writes its own", id)
		}
	}
	if !expr.Equal(b.Comp.EntityVar(794, false).Value(), 1.0) || expr.Equal(b.Comp.EntityVar(794, false).Value(), 0.0) {
		t.Fatal("#794 == 0.0 (0x0C6F n31) holds for a body")
	}
}
