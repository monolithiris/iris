// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package entities

import (
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/script/scripttest"
)

// Catches: a made controller's graphs reading its AI's counts of failed ways (driver.PathFindFailuresClass, driver.PathFollowFailuresClass) as
// null: Uprising's units run the unstick behaviour 0x0C83 n5 on their made controllers (197,062 unanswered asks each in the census).
// The made world answers them from the controller's engine; an entity that is no made controller has no value.
func TestAMadeControllersWorldCountsItsAIsFailedWays(t *testing.T) {
	t.Parallel()
	names := scripttest.Names()
	ai := names.AI()
	c := &Entity{ID: 7, Pawn: 3, ai: driver.NewAIEngine(ai)}
	pawn := &Entity{ID: 3}
	w := &entityWorld{set: &Set{cfg: Config{Names: names}, list: []*Entity{c, pawn}, byID: map[uint32]*Entity{3: pawn, 7: c}}, entity: c}
	c.ai.Request(nodes.AIState{Kind: ai.Move, Entity: 7, Key: [3]int{1, 1, 1}, Fields: map[string]expr.Value{}, Event: func(int) {}}, true)
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 3203, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	comp := runtime.NewComponent(runtime.Config{Names: names, Entity: 7, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := comp.Create(store.Graph(3203), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	ask := func(class string, of uint32) expr.Value {
		inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 1}, true, expr.Entity{ID: of})
		return w.Native(expr.Config{"$": class, "m_controllerEntity": expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 1, "m_global": 0}}, inst)
	}
	c.ai.Failed()
	c.ai.FollowFailed()
	c.ai.FollowFailed()
	if got := ask(driver.PathFindFailuresClass, 7); got != 1 {
		t.Errorf("find failures: %v, want 1", got)
	}
	if got := ask(driver.PathFollowFailuresClass, 7); got != 2 {
		t.Errorf("follow failures: %v, want 2", got)
	}
	if got := ask(driver.PathFindFailuresClass, 3); got != nil {
		t.Errorf("the pawn's find failures: %v, want no value", got)
	}
}
