// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package workshop

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

func TestReevaluationKeepsArgumentsAlreadyWrittenToActions(t *testing.T) {
	comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names()})
	exec := Executor{argsRef: expr.VarRef{Scope: expr.InstanceScope, ID: ArgsVar}}
	for i := 1; i <= 2; i++ {
		inst, err := comp.Create(&graph.Graph{}, i, nil, -1, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		exec.lasting = append(exec.lasting, lastingInst{
			inst:   inst,
			reeval: reeval{args: []Value{Literal{V: i}}},
		})
	}
	argsOf := func(presentation int) expr.Array {
		t.Helper()
		inst := exec.lasting[presentation].inst
		v := inst.FindVar(exec.argsRef.Scope, exec.argsRef.ID, false)
		if v == nil {
			t.Fatal("presentation has no argument variable")
		}
		return v.Value().(expr.Array)
	}
	exec.reevaluate()
	original := argsOf(0)
	exec.reevaluate()
	exec.lasting[0].args[0] = Literal{V: 3}
	exec.reevaluate()
	exec.reevaluate()
	if first, second := argsOf(0)[0], argsOf(1)[0]; first != 3 || second != 2 || original[0] != 1 {
		t.Fatalf("arguments are %v, %v; original is %v, want 3, 2, 1", first, second, original[0])
	}
}
