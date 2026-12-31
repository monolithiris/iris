// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: a body under a Phase Out state with no IsPhased write (Cryo-Freeze 0x05FE n76) left in its enemies' reach, a type 1
// state (Meteor Strike 0x0C51 n161) in its allies' reach, or a state that ended still phasing the body.
func TestAPhaseOutStatePhasesItsBodyByItsType(t *testing.T) {
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 1, "states": [0, 1], "entries": [], "nodes": [
		{"pos": 0, "class": "STUStatescriptStatePhaseOut", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0, "server_only": 0,
		 "fields": {}},
		{"pos": 1, "class": "STUStatescriptStatePhaseOut", "uid": 1, "rid": 1, "remote": -1, "state": 1, "client_only": 0, "server_only": 0,
		 "fields": {"m_type": 1}}
		]}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	names := scripttest.Names()
	c := runtime.NewComponent(runtime.Config{Names: names, Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	check := func(when string, wantPhased, wantAllies bool) {
		t.Helper()
		if phased, allies := nodes.PhasedOut(c, names); phased != wantPhased || allies != wantAllies {
			t.Fatalf("%s: phased %v from allies %v, want %v %v", when, phased, allies, wantPhased, wantAllies)
		}
	}
	check("no state on", false, false)
	enemies, all := inst.State(0), inst.State(1)
	enemies.Begin(0)
	check("a type 0 state on", true, false)
	all.Begin(0)
	check("a type 1 state on", true, true)
	all.End(false)
	enemies.End(false)
	check("both ended", false, false)
	c.Set(names.PhasedVar(), true)
	check("IsPhased alone", true, false)
}
