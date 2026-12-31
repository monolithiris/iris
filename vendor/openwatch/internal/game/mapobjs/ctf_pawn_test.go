// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package mapobjs

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

type ctfPawnHost struct{ Host }

func (ctfPawnHost) EntityFacts(entity uint32) (driver.EntityFacts, bool) {
	switch entity {
	case 0xA0000100: // a player's entity: component 44 possesses its body
		return driver.EntityFacts{Player: true, Pawn: 0xA0000101, Controller: 0xA0000100}, true
	case 0xA0000101: // the player's body: no component 44 of its own
		return driver.EntityFacts{Controller: 0xA0000100}, true
	}
	return driver.EntityFacts{}, false
}

// Catches: STUConfigVarGetPrimaryPossessedEntity unanswered
// in a map object's world once STUConfigVarGetPrimaryPossessorEntity answered a body's player there (7f0b82170): Capture the Flag's 0xCDE n117 reads
// 0AC15F78(DB742151(carrier)) != carrier and n118 wrote it, null, as the carrier, so n374 dropped every flag on its pickup
// (match TestACapturedFlagScoresForTheCarriersTeam). A player's entity answers its body, a body and the object itself the null
// entity (no component 44), an entity the match does not know is not settled.
func TestAMapObjectWorldAnswersAPlayersPrimaryPossessedEntity(t *testing.T) {
	t.Parallel()
	w := &world{r: &Runner{host: ctfPawnHost{}}}
	for _, c := range []struct {
		entity uint32
		want   expr.Value
	}{{0xA0000100, expr.Entity{ID: 0xA0000101}}, {0xA0000101, expr.Entity{}}, {w.r.Entity(), expr.Entity{}}} {
		if v, ok := w.Fact(expr.PawnClass, c.entity, nil, nil); !ok || !reflect.DeepEqual(v, c.want) {
			t.Errorf("entity %X: %#v %v, want %#v", c.entity, v, ok, c.want)
		}
	}
	if v, ok := w.Fact(expr.PawnClass, 0xBEEF, nil, nil); ok {
		t.Errorf("an entity the match does not know settled: %#v", v)
	}
}
