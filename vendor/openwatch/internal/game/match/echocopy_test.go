// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package match

import (
	"sync"
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
)

// Catches: Echo's Duplicate making no copy. 0x19EB n4 (CreateEntity) makes the copy from STUConfigVarGetEntityDefinition {the target's entity}:
// the definition the target was made from; with no answer the state made nothing, var 38 stayed
// empty and n155's PlayScript of the copy's graph 0x1544 (48 states) had no target. Not parallel: runtime.BeginHook is global.
func TestEchoDuplicateMakesTheCopyAndRunsItsGraph(t *testing.T) {
	var mu sync.Mutex
	begun := 0
	runtime.BeginHook = func(inst *runtime.Instance, node *graph.Node) {
		if inst.Graph.Index == 0x1544 {
			mu.Lock()
			begun++
			mu.Unlock()
		}
	}
	defer func() { runtime.BeginHook = nil }()
	if run := duplicateScene(t, true); !run.started {
		t.Fatalf("the duplicate did not start")
	}
	if begun == 0 {
		t.Fatal("no state of the copy's graph 0x1544 began: the duplicate made no copy of the target")
	}
}
