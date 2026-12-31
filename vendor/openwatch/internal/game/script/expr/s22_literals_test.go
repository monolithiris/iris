// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
)

// Catches: STUConfigVarTournamentMode answering anything but false on a server.
func TestTournamentAdminIsOff(t *testing.T) {
	if v := expr.Evaluate(expr.Config{"$": expr.TournamentAdminClass}, newClassCtx()); v != false {
		t.Errorf("STUConfigVarTournamentMode = %v, want false", v)
	}
}

// Catches: STUConfigVarStringID answering anything but its m_hash qword as a kind-4 value, for the data's
// instances (0xF73's Named stage names, 0x0291AF3A9A13CC9D and 0x00A62F27E7F5179D).
func TestNamedHashIsItsQword(t *testing.T) {
	store := scripttest.Graphs(t)
	seen := 0
	for _, idx := range store.Indexes() {
		g := store.Graph(idx)
		if g == nil {
			continue
		}
		for _, n := range g.Nodes {
			if n == nil {
				continue
			}
			walkConfigs(map[string]any(n.Fields), func(o map[string]any) {
				if o["$"] != expr.NamedHashClass {
					return
				}
				seen++
				want := data.GUID64(o["m_hash"])
				if want == 0 {
					t.Fatalf("graph %X: STUConfigVarStringID without m_hash: %v", idx, o)
				}
				if v := expr.Evaluate(expr.Config(o), newClassCtx()); v != (expr.Asset{GUID: want}) {
					t.Errorf("graph %X: STUConfigVarStringID = %v, want asset %X", idx, v, want)
				}
			})
		}
	}
	if seen == 0 {
		t.Fatal("no graph uses STUConfigVarStringID (0xF73 holds two)")
	}
}
