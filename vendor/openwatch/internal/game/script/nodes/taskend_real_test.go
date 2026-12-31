// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// A mission task graph that reaches its End tells the entity's mission graph once: 0x1426 (the task 0x1424's task list plays)
// takes 025:70D to its End n15; the End sends 025:846 with 026:484 naming 0x1426, which 0x1424's entry n162 writes to its
// TaskScript variable (11263) on its way into the step sequencer's step plug.
// Catches: STUStatescriptActionSendAITaskComplete run as a plain action (the presentation stub), so no task ever finishes a mission step.
// Oracle: the data path (the only way into the sequencer's step plug is 025:846, which no graph sends); HYPOTHESIS s16-task-end.
func TestAMissionTaskThatEndsTellsItsMission(t *testing.T) {
	store := scripttest.Graphs(t)
	mission, task := store.Graph(0x1424), store.Graph(0x1426)
	if mission == nil || task == nil {
		t.Skip("graphs 0x1424 / 0x1426 not in the data")
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	root, err := c.Create(mission, runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	taskInst, err := c.Create(task, runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	if v := root.FindVar(expr.InstanceScope, 11263, false); v != nil && v.Value() != nil {
		t.Fatalf("TaskScript set before the task ended: %v", v.Value())
	}
	c.SendMessage(guidname.MessageComplete, nil, 1)
	for frame := 1; frame <= 3; frame++ {
		c.RunFrame(frame, nil)
	}
	if !taskInst.Finished {
		t.Fatal("the task graph ran its End but is not finished")
	}
	v := root.FindVar(expr.InstanceScope, 11263, false)
	want := expr.Asset{GUID: guidname.GraphObjectivePart}
	if v == nil || v.Value() != want {
		var got expr.Value
		if v != nil {
			got = v.Value()
		}
		t.Fatalf("mission 0x1424's TaskScript = %v, want %v (025:846 from the task's End)", got, want)
	}
}
