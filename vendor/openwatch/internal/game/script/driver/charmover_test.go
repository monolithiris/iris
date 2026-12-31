// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver

import (
	"testing"

	"openwatch/internal/game/script/expr"
)

// Catches: STUConfigVarDoesEntityHaveCharacterMoverComponent other than whether the entity's definition
// builds component 31 (STUCharacterMoverComponent) in the client, or an answer for an entity the match does not know.
func TestBodyWorldAnswersTheCharacterMoverComponent(t *testing.T) {
	t.Parallel()
	w := &BodyWorld{body: 0x10, Components: func(entity uint32) ([]string, bool) {
		switch entity {
		case 0x10:
			return []string{"STUCharacterMoverComponent"}, true
		case 0x11:
			return []string{"STUStatescriptComponent"}, true
		}
		return nil, false
	}}
	for _, c := range []struct {
		entity uint32
		want   expr.Value
		known  bool
	}{{0x10, true, true}, {0x11, false, true}} {
		if got, known := w.Fact(expr.CharacterMoverClass, c.entity, nil, nil); got != c.want || known != c.known {
			t.Errorf("entity %#x: %v %v, want %v %v", c.entity, got, known, c.want, c.known)
		}
	}
	if got, known := w.Fact(expr.CharacterMoverClass, 0x12, nil, nil); known && got == true {
		t.Errorf("unknown entity answered true")
	}
}
