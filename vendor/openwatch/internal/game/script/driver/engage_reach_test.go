// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"math"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/scripttest"
)

// Catches: an Eradicator that never took a target: 0xD9F n29 leaves its engage state's maxRange null, which read as a reach of 0.
func TestAnEngageStateWithNoMaxRangeHasNoDistanceLimit(t *testing.T) {
	names := scripttest.Names().AI()
	e := NewAIEngine(names)
	e.Request(nodes.AIState{Kind: names.Engage, Key: [3]int{1, 1, 1}, Fields: map[string]expr.Value{names.EngageInput: expr.Asset{GUID: 1}}}, true)
	if reach, ok := e.EngageReach(); !ok || !math.IsInf(reach, 1) {
		t.Fatalf("EngageReach = %v, %v, want no limit", reach, ok)
	}
	e.Request(nodes.AIState{Kind: names.Engage, Key: [3]int{1, 1, 1}, Fields: map[string]expr.Value{names.EngageInput: expr.Asset{GUID: 1}, names.EngageRange: 30.0}}, true)
	if reach, _ := e.EngageReach(); reach != 30 {
		t.Fatalf("EngageReach with a maxRange = %v, want 30", reach)
	}
}
