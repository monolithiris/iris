// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package query

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// Catches: the entity scale (STUConfigVarGetEntityScale) answered for an entity the world does not hold, or for an unset m_entity read as
// the asking entity. Stock evaluator evaluates m_entity (+0x10), takes the null id when it is unset or
// fails (no 1.74 instance leaves it unset: census 541 of 541), and answers nothing for an id the world does not find; a held entity answers its scale.
func TestTheEntityScaleIsUnansweredWithoutAHeldEntity(t *testing.T) {
	t.Parallel()
	w := &tableWorld{facts: map[uint32]Facts{7: {}}}
	a := &tableAsker{w: w, entity: 7, vars: map[int]expr.Value{1: expr.Entity{ID: 7}, 2: expr.Entity{ID: 9}}}
	scale := func(field any) data.Object {
		o := data.Object{"$": scaleClass}
		if field != nil {
			o["m_entity"] = field
		}
		return o
	}
	varOf := func(id int) any {
		return map[string]any{"$": "STUConfigVarDynamic", "m_identifier": id, stuname.M_global: 0}
	}
	for _, c := range []struct {
		name  string
		field any
		want  expr.Value
	}{{"held", varOf(1), 1.0}, {"not held", varOf(2), nil}} {
		got, ok := Native(w, scale(c.field), a)
		if !ok || got != c.want {
			t.Errorf("%s: Native = %#v %v, want %#v", c.name, got, ok, c.want)
		}
	}
}
