// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// Catches: STUConfigVarGetEntityVisualMovementSpeedScalar left null for an entity other than the asking body, or for the body before its first command (nl7).
// : a mover gives its +0x4D8, a held entity without one 1.0, an id that names nothing
// 0.0; every path writes. A training bot (A0000201 in 0EE3 n175) asked its own and read null.
func TestTheSpeedScaleOfAnyEntityIsNeverNull(t *testing.T) {
	two := 2.0
	facts := map[uint32]EntityFacts{
		0x10: {SpeedScale: &two}, // the body itself, before a command names its scale: its mover's
		0x20: {SpeedScale: &two}, // another body the match moves
		0x30: {},                 // a held entity without a mover (a player's entity)
	}
	w := &BodyWorld{body: 0x10, FilterFacts: func(entity uint32) (EntityFacts, bool) {
		f, ok := facts[entity]
		return f, ok
	}}
	for entity, want := range map[uint32]expr.Value{0x10: expr.F32(2), 0x20: expr.F32(2), 0x30: expr.F32(1), 0: expr.F32(0)} {
		if v, ok := w.Fact(stuname.STUConfigVarGetEntityVisualMovementSpeedScalar, entity, nil, nil); !ok || v != want {
			t.Fatalf("entity %X: %v %v, want %v", entity, v, ok, want)
		}
	}
	scale := expr.F32(0.5)
	w.SpeedScale = &scale
	if v, ok := w.Fact(stuname.STUConfigVarGetEntityVisualMovementSpeedScalar, 0x10, nil, nil); !ok || v != scale {
		t.Fatalf("own scale from the command: %v %v", v, ok)
	}
}
