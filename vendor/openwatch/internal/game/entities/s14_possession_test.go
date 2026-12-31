// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

type s14FactsHost struct{ Host }

func (s14FactsHost) EntityFacts(entity uint32) (driver.EntityFacts, bool) {
	if entity == 0xA0000100 {
		return driver.EntityFacts{Player: true, Pawn: 0xA0000110, Controlled: 0xA0000120}, true
	}
	return driver.EntityFacts{}, false
}

// Catches: STUConfigVarGetPrimaryAndCurrentPossessedEntities in a made entity's world left unanswered: a player's entity the
// host knows lists his controlled body then his primary possessable, an entity the match does not know is not settled.
func TestAMadeEntityWorldListsComponent44(t *testing.T) {
	t.Parallel()
	w := &entityWorld{set: &Set{cfg: Config{Host: s14FactsHost{}}}}
	want := expr.Array{expr.Entity{ID: 0xA0000120}, expr.Entity{ID: 0xA0000110}}
	if v, ok := w.Fact(expr.PossessionListClass, 0xA0000100, nil, nil); !ok || !reflect.DeepEqual(v, want) {
		t.Errorf("a player's entity: %#v %v, want %#v", v, ok, want)
	}
	if v, ok := w.Fact(expr.PossessionListClass, 0xBEEF, nil, nil); ok {
		t.Errorf("an entity the match does not know settled: %#v", v)
	}
}
