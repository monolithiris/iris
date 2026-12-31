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

// Catches a collision animation (STUStatescriptStateScriptedPathdataInvalidate) whose m_buildWithCurrentPose holds staying on: the stock begin finishes it at once
// instead of pushing its alias; one whose m_buildWithCurrentPose is false stays on.
func TestACollisionAnimationWithItsConditionFinishesAtOnce(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 1, "states": [0, 1], "entries": [], "nodes": [
		{"pos": 0, "class": "STUStatescriptStateScriptedPathdataInvalidate", "uid": 0, "rid": 0, "remote": -1, "state": 0, "client_only": 0, "server_only": 0,
		 "fields": {"m_isState": 1, "m_buildWithCurrentPose": {"$": "STUConfigVarBool", "m_value": 1}}},
		{"pos": 1, "class": "STUStatescriptStateScriptedPathdataInvalidate", "uid": 1, "rid": 1, "remote": -1, "state": 1, "client_only": 0, "server_only": 0,
		 "fields": {"m_isState": 1, "m_buildWithCurrentPose": {"$": "STUConfigVarBool", "m_value": 0}}}
		]}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: 1, World: &runtime.BaseWorld{}, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(1), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	c.RunFrame(0, nil)
	inst.State(0).Begin(0)
	inst.State(1).Begin(0)
	c.RunFrame(1, nil)
	if inst.State(0).Active {
		t.Fatal("the collision animation whose condition holds is still on, want finished at its begin")
	}
	if !inst.State(1).Active {
		t.Fatal("the collision animation whose condition is false ended")
	}
}
