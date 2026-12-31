// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/stu/stuname"
)

// replayWorld makes replay 7 and keeps the orders it is given.
type replayWorld struct {
	orderWorld
	asked []nodes.Order
}

func (w *replayWorld) MakeReplay(o nodes.Order) (int, bool) {
	w.asked = append(w.asked, o)
	return 7, true
}

// Catches: the make replay (STUStatescriptActionGenerateReplayReel, the death script 0x1CB n2) leaving its output m_out_reelID (0x55E) at -1 when the world
// made a replay, so the play state n4 hands the client no id; or not handing the engine its order and following its plug. A
// world that makes none leaves the variable as it is.
func TestTheMakeReplayWritesTheWorldsIDIntoItsOutput(t *testing.T) {
	t.Parallel()
	maker := actionNode(1, stuname.STUStatescriptActionGenerateReplayReel, `, "m_out_reelID": `+dynamicVar(30)+`, "m_desiredReelLength": `+floatVar(7)+`, "m_outPlug": `+outPlugTo(2))
	w := &replayWorld{}
	_, inst := rigOn(t, w, []int{0}, node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)), maker, setVarThen(2, 50, 1, -1))
	writeVar(inst, 30, -1)
	inst.State(0).Begin(0)
	if !varIs(inst, 30, 7) || !varIs(inst, 50, 1) || len(w.asked) != 1 || len(w.orders) != 1 || w.orders[0].Class != stuname.STUStatescriptActionGenerateReplayReel {
		t.Fatalf("0x55E %v, plug %v, asked %d, orders %+v", varOf(inst, 30), varIs(inst, 50, 1), len(w.asked), w.orders)
	}
	plain := &orderWorld{}
	_, inst = rigOn(t, plain, []int{0}, node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)), maker, setVarThen(2, 50, 1, -1))
	writeVar(inst, 30, -1)
	inst.State(0).Begin(0)
	if !varIs(inst, 30, -1) || len(plain.orders) != 1 {
		t.Fatalf("no replay made, yet 0x55E %v, orders %d", varOf(inst, 30), len(plain.orders))
	}
}
