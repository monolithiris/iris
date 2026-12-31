// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package driver_test

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: STUConfigVarAIGetNumConsecutivePathFindFailures and STUConfigVarAIGetNumConsecutivePathFollowFailures read null in the world of the
// controller that asks (0x0C83 n5, the AI's unstick behaviour: 21,147 and 197,062 unanswered asks in the census, so it never ran), or
// counted unlike the server-only reading (driver.PathFindFailuresClass): a failed search adds one to the first and a found way
// zeroes it; a walk that gives up adds one to the second and an arrival zeroes it.
func TestAControllersWorldCountsItsAIsFailedWays(t *testing.T) {
	t.Parallel()
	names := scripttest.Names().AI()
	engine := driver.NewAIEngine(names)
	var events []int
	engine.Request(nodes.AIState{Kind: names.Move, Key: [3]int{1, 2, 1}, Fields: map[string]expr.Value{}, Event: func(code int) { events = append(events, code) }}, true)
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 3203, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	const controller, other uint32 = 0x80000600, 0x80000700
	w := driver.NewBodyWorld(0, 0, controller, nil)
	w.AI = driver.AIHooks{Request: engine.Request, Engine: engine, Controller: controller}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: controller, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(3203), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	ask := func(class string, of uint32) expr.Value {
		inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 1}, true, expr.Entity{ID: of})
		return w.Native(expr.Config{"$": class, "m_controllerEntity": expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 1, "m_global": 0}}, inst)
	}
	counts := func(step string, find, follow int) {
		t.Helper()
		if got := ask(driver.PathFindFailuresClass, controller); got != find {
			t.Errorf("%s: find failures %v, want %d", step, got, find)
		}
		if got := ask(driver.PathFollowFailuresClass, controller); got != follow {
			t.Errorf("%s: follow failures %v, want %d", step, got, follow)
		}
	}
	counts("at the start", 0, 0)
	engine.Failed()
	engine.Failed()
	counts("two failed searches", 2, 0)
	engine.PathFoundAt(expr.Vec3{X: 1})
	engine.Failed()
	engine.PathFoundAt(expr.Vec3{X: 1})
	counts("same path found after a failed search", 0, 0)
	engine.ArrivedAt(expr.Vec3{X: 1})
	engine.FollowFailed()
	engine.FollowFailed()
	engine.FollowFailed()
	counts("a way found, three walks given up", 0, 3)
	engine.ArrivedAt(expr.Vec3{X: 1})
	counts("arrived", 0, 0)
	if got := ask(driver.PathFindFailuresClass, other); got != nil {
		t.Errorf("another entity's find failures: %v, want no value", got)
	}
}
