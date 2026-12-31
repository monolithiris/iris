// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package modescript

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/driver"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
)

// Catches: STUConfigVarGetPrimaryAndCurrentPossessedEntities in the mode's world listing the entity itself (the old HYPOTHESIS: a Workshop Kill's instigator, param
// 142 of 0x1F15/0x2470/0x2E1D, then named the player's entity, not his body) where lists component 44: a player's
// entity his body, a known entity without component 44 and the mode entity nothing.
func TestTheModeWorldListsComponent44(t *testing.T) {
	t.Parallel()
	const player, body, other = 0x101, 0x301, 0x2001
	facts := func(entity uint32) (driver.EntityFacts, bool) {
		switch entity {
		case player:
			return driver.EntityFacts{Player: true, Pawn: body, Controlled: body}, true
		case other:
			return driver.EntityFacts{}, true
		}
		return driver.EntityFacts{}, false
	}
	for _, c := range []struct {
		entity uint32
		want   expr.Value
	}{{player, expr.Array{expr.Entity{ID: body}}}, {other, expr.Array{}}, {modeEntity, expr.Array{}}} {
		r, err := Start(Config{Graphs: madeGraphs(t, nil, setVar(1, 5, `{"$": "STUConfigVarGetPrimaryAndCurrentPossessedEntities", "m_entity": `+dynamic(9)+`}`)),
			Names: scripttest.Names(), Mode: madeMode, Entity: modeEntity, Facts: twoTeams(), EntityFacts: facts})
		if err != nil {
			t.Fatal(err)
		}
		r.Inst.Write(expr.VarRef{Scope: expr.InstanceScope, ID: 9}, true, expr.Entity{ID: c.entity})
		runFor(r, 0, 2)
		if got := varOf(r, 5); !reflect.DeepEqual(got, c.want) {
			t.Errorf("the possession list of %X is %#v, want %#v", c.entity, got, c.want)
		}
	}
}
