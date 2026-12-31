// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"openwatch/internal/game/guidname"
	"os"
	"testing"

	"openwatch/internal/game/entities"
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Unit integration of the original configured cards. Starting a card explicitly
// isolates its generic consumer; this is not mission progression or E2E proof.
func TestInstalledStormRisingConfiguredCardsCreateOriginalChildren(t *testing.T) {
	if os.Getenv("OPENWATCH_TEST_GAME") == "" {
		t.Skip("set OPENWATCH_TEST_GAME to inspect local game data")
	}
	store := scripttest.Graphs(t)
	record, ok := store.Record(0x0308000000000001)
	if !ok {
		t.Fatal("mission definition missing")
	}
	configured := data.Obj(record.Fields["m_missionFlowScript"])
	values := entities.Overrides(graph.BodyGraph{Graph: 0x1954, Overrides: data.Lst(configured["m_overrides"])}, nil, scripttest.Names())
	c := runtime.NewComponent(runtime.Config{Entity: 1, Graphs: store, Registry: nodes.New(), Names: scripttest.Names(), World: &runtime.BaseWorld{}})
	c.PublicDefaults = true
	inst, err := c.Create(store.Graph(0x1954), runtime.NoID, nil, -1, values, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	checked := 0
	for _, card := range inst.Graph.Nodes {
		if card == nil || card.Class != "STUStatescriptStateAIMissionFlowObjective" {
			continue
		}
		configuration, ok := inst.Evaluate(card.Field("m_subscriptConfiguration"), nil).(expr.Map)
		if !ok {
			t.Fatalf("card %d has no configured graph map", card.Pos)
		}
		var want uint64
		for _, pair := range configuration.Items {
			if pair.Key == (expr.Asset{GUID: guidname.IdentifierGraphOverridesKey}) {
				if reference, ok := pair.Value.(expr.Asset); ok {
					want = reference.GUID
				}
			}
		}
		state := inst.State(card.State)
		state.Begin(0)
		found := false
		for _, child := range c.Instances() {
			if child.Parent == inst && child.ParentState == card.State && child.Graph.Index == int(want&0xFFFF) {
				found = true
			}
		}
		if want == 0 || !found {
			t.Fatalf("card %d did not create original configured child %016X", card.Pos, want)
		}
		checked++
		state.End(false)
	}
	if checked != 7 {
		t.Fatalf("checked %d original cards, want 7", checked)
	}
}
