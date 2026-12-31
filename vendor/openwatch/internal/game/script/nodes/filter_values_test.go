// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
)

// "Keep finding what passes a filter" keeps every item of a list source, not only its entities: the client's refresh
// tests an entity with the filter and keeps any other value when the filter's condition passes (or there is none).
// 0C90 n1107 copies the teammates' heroes (#8429, hero assets) into the hero limit's block list #10476 this way; read as
// entities they were dropped, the list stayed empty and a teammate could lock in the hero another one held (s86).
func TestAFilterKeepsTheValuesOfAListSource(t *testing.T) {
	t.Parallel()
	fields := fmt.Sprintf(`, "m_array": %s, "m_out_array": %s`, dynamicVar(41), dynamicVar(40))
	c, inst := castRig(t, &fadeWorld{}, node(0, 0, "STUStatescriptStateFilterArray", fields))
	heroes := expr.Array{expr.Asset{GUID: guidname.HeroReinhardt}, expr.Entity{ID: 5}, expr.Asset{GUID: guidname.HeroGenji}}
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 41}, true, heroes)
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	if got := varOf(inst, 40); !expr.Equal(got, heroes) {
		t.Errorf("the filter's variable is %v, want the source's items %v in order", got, heroes)
	}
}

// Catches: a filter whose variable is given the list it builds its next refresh in: a refresh after the source changed wrote
// over the value the variable held before. The value written stays as it was while the filter goes on.
func TestAFilterLeavesTheListItWroteAlone(t *testing.T) {
	t.Parallel()
	fields := fmt.Sprintf(`, "m_array": %s, "m_out_array": %s`, dynamicVar(41), dynamicVar(40))
	c, inst := castRig(t, &fadeWorld{}, node(0, 0, "STUStatescriptStateFilterArray", fields))
	source := expr.VarRef{Scope: expr.InstanceScope, ID: 41}
	inst.Write(source, true, expr.Array{expr.Entity{ID: 5}, expr.Entity{ID: 6}})
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	first := varOf(inst, 40)
	for frame, list := range []expr.Array{{expr.Entity{ID: 7}}, {expr.Entity{ID: 8}, expr.Entity{ID: 9}}} {
		inst.Write(source, true, list)
		c.RunFrame(frame+1, nil)
		if got := varOf(inst, 40); !expr.Same(got, list) {
			t.Errorf("frame %d: the filter's variable is %v, want %v", frame+1, got, list)
		}
	}
	if want := (expr.Array{expr.Entity{ID: 5}, expr.Entity{ID: 6}}); !expr.Same(first, want) {
		t.Errorf("the value first written is %v now, want %v", first, want)
	}
}
