// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// A movement state's number read of an unwritten variable is 0 whatever the reader's default (expr.NoneIsZero: the client's
// dynamic read makes the variable and answers none, which ToFloat reads as 0.0), for every class of default the
// movement states use: a multiply's empty 1 (mod operations), FLT_MIN / FLT_MAX (clamp bounds), the thrust's default speed
// and the view lock's +-9999999. No config var keeps the default, a written variable its value, and a config var of another
// class that answers nothing its default.
//
// Catches: an unset variable read as the default (emote 0x23A n111 x Scale = 1 let the server walk on through the emote).
// Oracle: client / /; the playtest 20261107-1032 throttles.
func TestAMovementStatesUnwrittenVariableReadsZero(t *testing.T) {
	t.Parallel()
	g := scripttest.Graphs(t).Graph(0x23A)
	if g == nil {
		t.Fatal("no graph 23A")
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Registry: runtime.NewRegistry(), Names: scripttest.Names()})
	inst, err := c.Create(g, runtime.NoID, nil, -1, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	scale := data.Object{"$": "STUConfigVarDynamic", "m_identifier": 2101}
	other := data.Object{"$": "STU_00000000"}
	for _, def := range []float64{1, fltMin, fltMax, 0.5, -9999999, 9999999} {
		if got := number(inst, scale, def); got != 0 {
			t.Errorf("unwritten var 2101, default %v: %v, want 0", def, got)
		}
		if got := number(inst, nil, def); got != def {
			t.Errorf("no config var, default %v: %v, want the default", def, got)
		}
		if got := number(inst, other, def); got != def {
			t.Errorf("a config var that answers nothing, default %v: %v, want the default", def, got)
		}
	}
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 2101}, true, 0.25)
	if got := number(inst, scale, 1); got != 0.25 {
		t.Errorf("var 2101 written 0.25: %v", got)
	}
}
