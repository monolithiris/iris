// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/gamedata/gamedatatest"
	"openwatch/internal/game/guidname"
	"openwatch/internal/game/models"
	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
)

// Catches: STUConfigVarGetEntityHasHardPoint left null.: true for a hard point of the entity's
// model, false for one it lacks or an entity not held (always a bool).
func TestTheModelHasItsHardPoint(t *testing.T) {
	t.Parallel()
	store := gamedatatest.Graphs(t)
	const body = 7
	w := driver.NewBodyWorld(0, 0, body, nil)
	w.Model, w.Animations = store.Bodies()[guidname.EntityWidowmaker].Model, models.New(store)
	w.Origin = &expr.Vec3{}
	w.Facing = &[2]int{0, 0}
	inst := fx4Instance(t, w, body)
	ask := func(entity uint32, point string) (expr.Value, bool) {
		cfg := expr.Config{"$": expr.HasHardPointClass, "m_hardPoint": map[string]any{"$": "STUConfigVarHardPoint", "m_hardPoint": point}}
		return w.Fact(expr.HasHardPointClass, entity, cfg, inst)
	}
	if got, ok := ask(body, "0x0DC0000000000055"); !ok || got != true {
		t.Errorf("a hard point of the model = %v, %v, want true", got, ok)
	}
	if got, ok := ask(body, "0x0DC000000000FFFF"); !ok || got != false {
		t.Errorf("a hard point the model lacks = %v, %v, want false", got, ok)
	}
	if got, ok := ask(body+1, "0x0DC0000000000055"); !ok || got != false {
		t.Errorf("an entity with no known model = %v, %v, want false", got, ok)
	}
}

// Catches: STUConfigVarIsEntityFullAITeamMember left null.: the flag of the definition's component 92, for an entity the world holds; no
// value for one it does not hold.
func TestTheAIFlagIsAskedOfTheEntity(t *testing.T) {
	t.Parallel()
	const flagged, unflagged, none = 7, 8, 9
	w := driver.NewBodyWorld(0, 0, 1, nil)
	w.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) {
		switch entity {
		case flagged:
			return driver.EntityFacts{Bot: true}, true
		case unflagged:
			return driver.EntityFacts{Bot: true, AIUnflagged: true}, true
		}
		return driver.EntityFacts{}, false
	}
	for _, tc := range []struct {
		entity uint32
		want   expr.Value
		ok     bool
	}{{flagged, false, true}, {unflagged, true, true}, {none, nil, false}} {
		if got, ok := w.Fact(expr.AIUnflaggedClass, tc.entity, expr.Config{"$": expr.AIUnflaggedClass}, nil); got != tc.want || ok != tc.ok {
			t.Errorf("entity %d = %v, %v, want %v, %v", tc.entity, got, ok, tc.want, tc.ok)
		}
	}
}
