// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// tableWorld keeps the graph table its graphs hold on.
type tableWorld struct {
	runtime.BaseWorld
	held map[*runtime.State]nodes.GraphOverride
}

func (w *tableWorld) OverrideGraphs(key *runtime.State, o nodes.GraphOverride, on bool) {
	if on {
		w.held[key] = o
	} else {
		delete(w.held, key)
	}
}

// The graph table tells its world the replacement and the addition it holds while it is on, and takes them back at its end
// (0x2250 pos 0: 0x5E6 runs as 0xCD4, and the definition 0x...8BA runs 0x22F0 besides its own).
func TestTheGraphTableHoldsItsReplacementsAndAdditionsWhileOn(t *testing.T) {
	t.Parallel()
	w := &tableWorld{held: map[*runtime.State]nodes.GraphOverride{}}
	_, inst := rigOn(t, w, []int{0}, node(0, 0, stuname.STUStatescriptStateManageScripts, `, "m_entries": [
		{"$": "STUStatescriptManageScriptsEntryReplace", "m_withThisScript": {"$": "STUConfigVarStatescriptGraph", "m_graph": "0x0580000000000CD4"}, "m_replaceThisScript": {"$": "STUConfigVarStatescriptGraphNoDependency", "m_graph": "0x05800000000005E6"}},
		{"$": "STUStatescriptManageScriptsEntryAdd", "m_addThisScript": {"$": "STUConfigVarStatescriptGraph", "m_graph": "0x05800000000022F0"}, "m_forThisEntityDef": {"$": "STUConfigVarEntityDefinitionNoDependencyHack", "m_entityDef": "0x04000000000008BA"}}]`))
	inst.State(0).Begin(0)
	if len(w.held) != 1 {
		t.Fatalf("%d tables held, want 1", len(w.held))
	}
	for _, o := range w.held {
		if o.Replace[0x5E6] != 0xCD4 {
			t.Errorf("0x5E6 runs as %#x, want 0xCD4", o.Replace[0x5E6])
		}
		if added := o.Added[guidname.EntityMei]; len(added) != 1 || added[0] != 0x22F0 {
			t.Errorf("the definition runs %#x besides its own, want [0x22F0]", added)
		}
	}
	inst.State(0).End(true)
	if len(w.held) != 0 {
		t.Errorf("the table is still held after the state's end")
	}
}
