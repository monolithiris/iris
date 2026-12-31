// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: two changes of an AIMissionFlow's m_forceObjectiveIndex before its jump ran queued two jumps. The client's index
// change drops a jump still queued (: the first type-1 event of this state with
// param 2 is unlinked) before it posts the new one, so one jump runs, to the last index.
func TestAMissionFlowIndexChangeDropsTheJumpStillQueued(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs":[{"index":1,"states":[0],"entries":[],"nodes":[
	{"pos":0,"rid":0,"state":0,"remote":-1,"class":"STUStatescriptStateAIMissionFlow","fields":{
	 "m_forceObjectiveIndex":{"$":"STUConfigVarDynamic","m_identifier":21},
	 "m_objectiveSubgraphPlug":[{"$":"STUStatescriptSubgraphPlug","links":[]},{"$":"STUStatescriptSubgraphPlug","links":[]},
	  {"$":"STUStatescriptSubgraphPlug","links":[]},{"$":"STUStatescriptSubgraphPlug","links":[]}]}}]}],"bodies":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Names: scripttest.Names(), Registry: New(), Graphs: store, World: &runtime.BaseWorld{}})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 21}, true, -1)
	c.RunFrame(0, nil)
	st := inst.State(0)
	st.Begin(0)
	q, ok := stateOf[*indexedSequence](st)
	if !ok {
		t.Fatal("STUStatescriptStateAIMissionFlow is not an indexedSequence")
	}
	jumps := func() int {
		n := 0
		for _, e := range inst.Queue() {
			if e.Kind == runtime.Timer && e.State == st && e.Param == sequenceJump {
				n++
			}
		}
		return n
	}
	for _, index := range []int{1, 2} {
		inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 21}, true, index)
		q.DependencyChanged()
	}
	if got := jumps(); got != 1 {
		t.Fatalf("%d jumps queued after two index changes, want 1", got)
	}
	if q.seen != 2 {
		t.Fatalf("index seen %d, want 2", q.seen)
	}
}
