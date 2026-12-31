// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/runtime"
)

// A PlayScript state that finishes follows its m_onAllStoppedPlug: the finish follows the class's end plug through
// slot 53, which for STUStatescriptStatePlayScript is, a follow of node
// +0x128, m_onAllStoppedPlug; the class has no m_onFinishedPlug. Its abort follows m_onAbortPlug.
func TestAFinishedPlayScriptStateFollowsItsAllStoppedPlug(t *testing.T) {
	t.Parallel()
	for _, finished := range []bool{true, false} {
		_, inst := rigOn(t, &runtime.BaseWorld{}, []int{0},
			node(0, 0, "STUStatescriptStatePlayScript", `, "m_onAllStoppedPlug": `+outPlugTo(1)+`, "m_onAbortPlug": `+outPlugTo(2)),
			setVarThen(1, 5, 1, -1), setVarThen(2, 6, 1, -1))
		state := inst.State(0)
		state.Begin(0)
		state.End(finished)
		if stopped, aborted := varIs(inst, 5, 1), varIs(inst, 6, 1); stopped != finished || aborted == finished {
			t.Errorf("finished %v: all-stopped plug followed %v, abort plug followed %v", finished, stopped, aborted)
		}
	}
}
