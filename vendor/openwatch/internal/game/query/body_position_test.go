// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
)

// Catches: STUConfigVarGetEntityBasePosition answering another body's feet: an entity with the character mover answers
// Mover_BodyPosition, the feet plus Mover_BodyOffset along its up row (Facts.Lift), one without its place;
// an entity the world does not hold answers nothing.
func TestTheBodyPositionIsTheFeetRaisedByTheBodyOffset(t *testing.T) {
	t.Parallel()
	w := &tableWorld{facts: map[uint32]Facts{
		7: {Entity: 7, Position: [3]float64{1, 2, 3}, Lift: 0.5, Hero: true},
		8: {Entity: 8, Position: [3]float64{4, 5, 6}},
	}}
	a := &tableAsker{w: w, entity: 7, vars: map[int]expr.Value{1: expr.Entity{ID: 7}, 2: expr.Entity{ID: 8}, 3: expr.Entity{ID: 9}}}
	ground := func(id int) data.Object {
		return data.Object{"$": groundClass, "m_entity": map[string]any{"$": "STUConfigVarDynamic", "m_identifier": id, "m_global": 0}}
	}
	for _, c := range []struct {
		name string
		id   int
		want expr.Value
	}{
		{"a body", 1, expr.Vec3{X: 1, Y: 2.5, Z: 3}},
		{"no mover", 2, expr.Vec3{X: 4, Y: 5, Z: 6}},
		{"not held", 3, nil},
	} {
		got, ok := Native(w, ground(c.id), a)
		if !ok || got != c.want {
			t.Errorf("%s: Native = %#v %v, want %#v", c.name, got, ok, c.want)
		}
	}
	if got, _ := Native(w, data.Object{"$": positionClass, "m_entity": ground(1)["m_entity"]}, a); got != (expr.Vec3{X: 1, Y: 2, Z: 3}) {
		t.Errorf("the place (STUConfigVarGetEntityPosition) took the lift: %#v", got)
	}
}
