// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// teamWorld keeps the team indices it is given.
type teamWorld struct {
	runtime.BaseWorld
	teams map[uint32]int
}

func (w *teamWorld) SetTeamIndex(entity uint32, team int) bool { w.teams[entity] = team; return true }

// Catches: STUStatescriptActionSetTeamIndex (no client code) giving no entity a team, or not following its out plug: an action with no targets
// gives the graph's own entity its team index, one with targets each of them.
func TestSetTeamIndexGivesItsTargetsTheirTeam(t *testing.T) {
	t.Parallel()
	w := &teamWorld{teams: map[uint32]int{}}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, stuname.STUStatescriptActionSetTeamIndex, `, "m_teamIndex": `+intVar(1)+`, "m_outPlug": `+outPlugTo(2)),
		actionNode(2, stuname.STUStatescriptActionSetTeamIndex, `, "m_teamIndex": `+intVar(-1)+`, "m_targets": `+dynamicVar(20)+`, "m_outPlug": `+outPlugTo(3)),
		setVarThen(3, 50, 1, -1))
	writeVar(inst, 20, expr.Array{expr.Entity{ID: bystander}})
	inst.State(0).Begin(0)
	if own, ok := w.teams[inst.Comp.Entity]; !ok || own != 1 || w.teams[bystander] != -1 || !varIs(inst, 50, 1) {
		t.Fatalf("the teams given %v (own entity %08X); the plug followed %v", w.teams, inst.Comp.Entity, varIs(inst, 50, 1))
	}
}
