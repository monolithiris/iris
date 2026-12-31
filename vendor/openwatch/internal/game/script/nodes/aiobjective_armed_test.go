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

// Catches: arming a step sequencer (STUStatescriptStateAIObjective) kept nothing in #13938e. The client's arming
// writes the instance's graph (+0x1E8) under the key 0x36720000 while the variable is unset or holds id 0, and its disarming
// sets it back to 0 while it still holds that graph.
func TestAnArmedStepSequencerKeepsItsGraphInTheEntity(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs":[
	{"index":7,"states":[0],"entries":[],"nodes":[{"pos":0,"rid":0,"state":0,"remote":-1,"class":"STUStatescriptStateAIObjective","fields":{}}]},
	{"index":8,"states":[0],"entries":[],"nodes":[{"pos":0,"rid":0,"state":0,"remote":-1,"class":"STUStatescriptStateAIObjective","fields":{}}]}],
	"bodies":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Entity: 1, Names: scripttest.Names(), Registry: New(), Graphs: store,
		World: &tagWorld{tags: map[uint32]map[uint64]bool{}}})
	var seqs []*stepSequence
	for _, index := range []int{7, 8} {
		inst, err := c.Create(store.Graph(index), runtime.NoID, nil, -1, nil, true)
		if err != nil {
			t.Fatal(err)
		}
		c.RunFrame(0, nil)
		inst.State(0).Begin(0)
		seq, ok := stateOf[*stepSequence](inst.State(0))
		if !ok {
			t.Fatal("STUStatescriptStateAIObjective is not a stepSequence")
		}
		seqs = append(seqs, seq)
	}
	armed := func() uint64 {
		if v := c.EntityVar(armedObjectiveVar, false); v != nil {
			if a, ok := v.Value().(expr.Asset); ok {
				return a.GUID
			}
		}
		return 0
	}
	first := uint64(graph.GraphType)<<48 | 7
	seqs[0].arm()
	if got := armed(); got != first {
		t.Fatalf("armed: #13938e = %X, want %X", got, first)
	}
	seqs[1].arm()
	if got := armed(); got != first {
		t.Fatalf("a second sequencer's arming overwrote the first's graph: #13938e = %X", got)
	}
	seqs[1].disarm()
	if got := armed(); got != first {
		t.Fatalf("the second's disarming cleared the first's graph: #13938e = %X", got)
	}
	seqs[0].disarm()
	if got := armed(); got != 0 {
		t.Fatalf("disarmed: #13938e = %X, want 0", got)
	}
}
