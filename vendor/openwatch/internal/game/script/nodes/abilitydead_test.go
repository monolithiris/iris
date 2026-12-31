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

// The client's start check and keep check ask whether the owner is dead unless the node's
// m_allowAbilityToStartWhileDead (+0x1B8) / m_allowAbilityToContinueWhileDead (+0x1B0) is true: a dead owner's press starts
// nothing and a running ability stops at the death, and each field lifts its own check. Fails while the fields are not read.
func TestADeadOwnersAbilityStartsAndRunsOnlyWhenTheNodeAllowsIt(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name           string
		fields         string
		deadAtPress    bool
		runsAfterPress bool
		runsAfterDeath bool
	}{
		{"plain, dead at the press", ``, true, false, false},
		{"start allowed, dead at the press", `, "m_allowAbilityToStartWhileDead": ` + boolVar(1), true, true, false},
		{"both allowed, dead at the press", `, "m_allowAbilityToStartWhileDead": ` + boolVar(1) + `, "m_allowAbilityToContinueWhileDead": ` + boolVar(1), true, true, true},
		{"plain, dies while running", ``, false, true, false},
		{"continue allowed, dies while running", `, "m_allowAbilityToContinueWhileDead": ` + boolVar(1), false, true, true},
	} {
		store, err := graph.Parse([]byte(`{"graphs": [{"index": 1, "states": [0], "entries": [], "nodes": [
			{"pos": 0, "class": "STUStatescriptStateAbility", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0,
			 "server_only": 0, "fields": {"m_startButton": {"$": "STUConfigVarInt", "m_value": 35}` + c.fields + `}}
			]}], "bodies": {}}`))
		if err != nil {
			t.Fatal(err)
		}
		comp := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
		inst, err := comp.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
		if err != nil {
			t.Fatal(err)
		}
		s := inst.State(0)
		a := s.H.(*nodes.Ability)
		s.Begin(0)
		comp.OwnerDead = c.deadAtPress
		a.Button(35, true)
		a.Tick()
		if got := a.Busy(); got != c.runsAfterPress {
			t.Errorf("%s: running after the press = %v, want %v", c.name, got, c.runsAfterPress)
		}
		comp.OwnerDead = true
		a.Tick()
		if got := a.Busy(); got != c.runsAfterDeath {
			t.Errorf("%s: running after the death = %v, want %v", c.name, got, c.runsAfterDeath)
		}
	}
}
