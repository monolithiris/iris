// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"fmt"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// A filter whose m_clearArrayWhenStateEnds is set empties its variable at its end; one without keeps the last entities (the client's end
// tests +0x110 and resets m_out_array through).
func TestAFilterEmptiesItsVariableAtItsEndOnlyWhenItSaysSo(t *testing.T) {
	t.Parallel()
	for _, clear := range []bool{true, false} {
		fields := fmt.Sprintf(`, "m_array": %s, "m_out_array": %s, "m_clearArrayWhenStateEnds": %v`, dynamicVar(41), dynamicVar(40), clear)
		c, inst := castRig(t, &fadeWorld{}, node(0, 0, stuname.STUStatescriptStateFilterArray, fields))
		inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 41}, true, expr.Array{expr.Entity{ID: 5}, expr.Entity{ID: 6}})
		c.RunFrame(0, nil)
		inst.State(0).Begin(0)
		if got, _ := varOf(inst, 40).(expr.Array); len(got) != 2 {
			t.Fatalf("clear=%v: after the begin %v, want 2 entities", clear, varOf(inst, 40))
		}
		inst.State(0).End(false)
		got, _ := varOf(inst, 40).(expr.Array)
		if want := 2; clear {
			want = 0
			if len(got) != want {
				t.Errorf("clear=%v: after the end %v, want empty", clear, varOf(inst, 40))
			}
		} else if len(got) != want {
			t.Errorf("clear=%v: after the end %v, want the 2 entities kept", clear, varOf(inst, 40))
		}
	}
}
