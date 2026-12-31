// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

type s14FactsHost struct{ Host }

func (s14FactsHost) EntityFacts(entity uint32) (driver.EntityFacts, bool) {
	switch entity {
	case 0xA0000100:
		return driver.EntityFacts{Player: true, Pawn: 0xA0000110, Controlled: 0xA0000110}, true
	case 0xA0000110:
		return driver.EntityFacts{}, true
	}
	return driver.EntityFacts{}, false
}

// Catches: STUConfigVarGetPrimaryAndCurrentPossessedEntities in a map object's world listing the entity itself (the old HYPOTHESIS) where lists the
// entity's component 44: a player's entity lists his body, the object itself and a body (no component 44) nothing, an entity the
// match does not know is not settled.
func TestAMapObjectWorldListsComponent44(t *testing.T) {
	t.Parallel()
	w := &world{r: &Runner{host: s14FactsHost{}}}
	self := w.r.Entity()
	for _, c := range []struct {
		entity uint32
		want   expr.Value
	}{{0xA0000100, expr.Array{expr.Entity{ID: 0xA0000110}}}, {0xA0000110, expr.Array{}}, {self, expr.Array{}}} {
		if v, ok := w.Fact(expr.PossessionListClass, c.entity, nil, nil); !ok || !reflect.DeepEqual(v, c.want) {
			t.Errorf("entity %X: %#v %v, want %#v", c.entity, v, ok, c.want)
		}
	}
	if v, ok := w.Fact(expr.PossessionListClass, 0xBEEF, nil, nil); ok {
		t.Errorf("an entity the match does not know settled: %#v", v)
	}
}
