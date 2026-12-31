// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// Catches: ValueOrDefault replacing a written zero / false by m_default. The client presets
// the out value unanswered (type 0xFF) and reads m_default only when m_value left it so; every write sets a type tag, so
// only nothing written (an unset variable: nil here) falls back, as in the client's cfg.rs.
func TestValueOrDefaultFallsBackOnlyWhenNothingWasWritten(t *testing.T) {
	cases := []struct {
		name    string
		written expr.Value
		def     expr.Config
	}{
		{"int", 0, expr.Config{"$": stuname.STUConfigVarInt, "m_value": 7}},
		{"bool", false, expr.Config{"$": stuname.STUConfigVarBool, "m_value": 1}},
		{"float", float32(0), expr.Config{"$": stuname.STUConfigVarFloat, "m_value": 2.5}},
	}
	for _, c := range cases {
		cfg := expr.Config{"$": stuname.STUConfigVarValueOrDefault, "m_value": dynamic(1, 0), "m_default": c.def}
		unset := newVars(map[int]expr.Value{})
		if got, want := expr.Evaluate(cfg, unset), expr.Evaluate(c.def, unset); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: unset variable gave %#v, want the default %#v", c.name, got, want)
		}
		written := newVars(map[int]expr.Value{1: c.written})
		if got := expr.Evaluate(cfg, written); !reflect.DeepEqual(got, c.written) {
			t.Errorf("%s: written %#v gave %#v, want it kept", c.name, c.written, got)
		}
	}
	// no m_value at all: the default
	cfg := expr.Config{"$": stuname.STUConfigVarValueOrDefault, "m_default": cases[0].def}
	if got := expr.Evaluate(cfg, newVars(nil)); !reflect.DeepEqual(got, expr.Evaluate(cases[0].def, newVars(nil))) {
		t.Errorf("no m_value gave %#v", got)
	}
}
