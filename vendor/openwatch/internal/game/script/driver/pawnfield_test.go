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
	"openwatch/internal/game/stu/stuname"
)

// STUConfigVarGetEntityCurrentPossessable is the body the player's entity m_controllerEntity
// names controls now (EntityFacts.Controlled: a held control, else the pawn); the null entity for a player with no body yet.
// After commit 488cc6c1 (expr/pawnfield_test.go).
func TestThePawnFieldIsThePawnOfAPlayersEntity(t *testing.T) {
	t.Parallel()
	store, err := graph.Parse([]byte(`{"graphs": [{"index": 4660, "fields": {}, "states": [], "entries": [], "nodes": []}], "bodies": {}}`))
	if err != nil {
		t.Fatal(err)
	}
	const player, body uint32 = 0xA0000100, 0xA0000101
	pawn := body
	w := driver.NewBodyWorld(0, 0, player, nil)
	w.FilterFacts = func(entity uint32) (driver.EntityFacts, bool) {
		if entity == player {
			return driver.EntityFacts{Player: true, Pawn: pawn, Controlled: pawn, Controller: player}, true
		}
		return driver.EntityFacts{}, false
	}
	c := runtime.NewComponent(runtime.Config{Names: scripttest.Names(), Entity: player, World: w, Registry: nodes.New(), Graphs: store})
	inst, err := c.Create(store.Graph(4660), runtime.NoID, nil, -1, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	cfg := expr.Config{"$": stuname.STUConfigVarGetEntityCurrentPossessable, stuname.M_controllerEntity: expr.Config{"$": stuname.STUConfigVarGetOwner}}
	if got := inst.Evaluate(cfg, nil); got != (expr.Entity{ID: body}) {
		t.Fatalf("the pawn field of the player's entity: %v, want its body %08X", got, body)
	}
	pawn = 0
	if got := inst.Evaluate(cfg, nil); got != (expr.Entity{}) {
		t.Fatalf("the pawn field of a player with no body: %v, want the null entity", got)
	}
}
