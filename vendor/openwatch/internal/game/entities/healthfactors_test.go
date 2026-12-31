// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities_test

import (
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// Catches: a made entity with health that lacks the client's combat factors.: the statescript component's first
// update writes entity variables 0x317..0x31A = 1.0 when the entity has component 0x33 (health), and only then; the bot AI's gate
// 0x0C6F n31 reads a target's 0x31A (#794) against 0.
func TestAMadeEntityWithHealthHoldsTheClientsCombatFactors(t *testing.T) {
	t.Parallel()
	b := newBench(t, entities.Config{})
	id, _ := b.set.MakeEntity(nodes.Making{Maker: body, Definition: petDef})
	comp := b.set.Get(id).Component()
	if comp == nil {
		t.Fatal("the pet has no statescript")
	}
	for key := 0x317; key <= 0x31A; key++ {
		v := comp.EntityVar(key, false)
		if v == nil || !expr.Same(v.Value(), 1.0) {
			t.Fatalf("the pet's entity variable 0x%X is %v, want 1.0", key, v)
		}
	}
}
