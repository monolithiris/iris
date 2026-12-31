// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

type pl6FactsHost struct{ Host }

func (pl6FactsHost) EntityFacts(entity uint32) (driver.EntityFacts, bool) {
	switch entity {
	case 0xA0000110: // a player's body: its controller is the player's entity
		return driver.EntityFacts{Controller: 0xA0000100}, true
	case 0xA0000200: // an entity with no controller (a made entity)
		return driver.EntityFacts{}, true
	}
	return driver.EntityFacts{}, false
}

// Catches: STUConfigVarGetPrimaryPossessorEntity unanswered (null) in a map object's world, where writes the owner of the entity's
// component 44 and the invalid id for none: the cart's 1225 n302 plays its script on DB742151(param 142), a pusher body's
// player. A body answers its player, the object itself and an entity with no controller the null entity, an entity the match
// does not know is not settled.
func TestAMapObjectWorldAnswersAnEntitysController(t *testing.T) {
	t.Parallel()
	w := &world{r: &Runner{host: pl6FactsHost{}}}
	for _, c := range []struct {
		entity uint32
		want   expr.Value
	}{{0xA0000110, expr.Entity{ID: 0xA0000100}}, {0xA0000200, expr.Entity{}}, {w.r.Entity(), expr.Entity{}}} {
		if v, ok := w.Fact("STUConfigVarGetPrimaryPossessorEntity", c.entity, nil, nil); !ok || !reflect.DeepEqual(v, c.want) {
			t.Errorf("entity %X: %#v %v, want %#v", c.entity, v, ok, c.want)
		}
	}
	if v, ok := w.Fact("STUConfigVarGetPrimaryPossessorEntity", 0xBEEF, nil, nil); ok {
		t.Errorf("an entity the match does not know settled: %#v", v)
	}
}
