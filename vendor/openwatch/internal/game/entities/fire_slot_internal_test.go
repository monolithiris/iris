// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

// Catches: the engaged target answered in fire-control slot 0 whatever slot the engage state names. STUConfigVarGetAITarget
// reads the controller's component 70 slot m_targetingID, and the engage state AF1A4047 carries the same uint m_targetingID of its
// parent STUStatescriptStateAimBase (schema), so the target sits in the slot the state names (0x0191 n4: 0; 0x1590 n7: null = 0). Fails
// without the slot read from the state (pl7 answered slot 0 only, and nothing for another slot or no engage state).
func TestTheEngagedTargetSitsInTheEngageStatesFireControlSlot(t *testing.T) {
	names := scripttest.Names().AI()
	engage := func(slot float64) *entityWorld {
		c := &Entity{ID: 7, ai: driver.NewAIEngine(names), target: 9}
		c.targets[int(slot)] = 9
		c.ai.Request(nodes.AIState{Kind: names.Engage, Entity: 7, Key: [3]int{1, 3, 1}, Fields: map[string]expr.Value{
			names.EngageInput: expr.Asset{GUID: guidname.IdentifierAIFirePrimary}, names.EngageRange: 10.0, names.EngageSlot: slot,
		}}, true)
		return &entityWorld{set: &Set{byID: map[uint32]*Entity{7: c}}}
	}
	for _, slot := range []int{0, 2} {
		w := engage(float64(slot))
		if got, ok := w.FireTarget(7, slot); !ok || got != 9 {
			t.Fatalf("slot %d named by the engage state: FireTarget = %d, %v, want 9, true", slot, got, ok)
		}
		if got, ok := w.FireTarget(7, slot+1); !ok || got != 0 {
			t.Fatalf("slot %d not named by the engage state: FireTarget = %d, %v, want an empty slot (0, true)", slot+1, got, ok)
		}
	}
	if _, ok := engage(0).FireTarget(8, 0); ok {
		t.Fatalf("an entity that is no made controller answered a fire-control slot")
	}
}
