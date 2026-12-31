// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// A BooleanSwitch re-checks its condition on a queued event, not inside the write: the stock watcher callback (slot 25,
// ) posts a kind-1 event for the node at the frame time comp+0x1e0
// (frame end +0x1e8 when node+0x7a is set) through, and the drain
// reads the condition as it is then. So a variable set and cleared again inside one chain is never seen true; set and left,
// it is (ds13; refutes the lead that the stock switch catches the transient).
func TestABooleanSwitchMissesAVariableSetAndClearedInOneChain(t *testing.T) {
	t.Parallel()
	for _, clear := range []bool{false, true} {
		last := -1
		if clear {
			last = 4
		}
		c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0, 1},
			node(0, 0, "STUStatescriptStateBooleanSwitch", `, "m_condition": `+dynamicVar(435)+`, "m_onTruePlug": `+outPlugTo(2)),
			node(1, 1, stuname.STUStatescriptStateDefer, `, "m_scope": 0, "m_onDeferredPlug": `+outPlugTo(3)),
			setVarThen(2, 5, 1, -1),
			setVarThen(3, 435, 1, last),
			setVarThen(4, 435, 0, -1))
		inst.State(0).Begin(0)
		c.RunFrame(1, nil)
		inst.State(1).Begin(0)
		c.RunFrame(2, nil)
		c.RunFrame(3, nil)
		if ran := varIs(inst, 5, 1); ran == clear {
			t.Errorf("cleared in the chain %v: true plug ran %v", clear, ran)
		}
	}
}
