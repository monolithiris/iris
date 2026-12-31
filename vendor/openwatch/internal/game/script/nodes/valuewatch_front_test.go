// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// Catches: the value watch's change (STUStatescriptStateWatch) queued after the events of its time. The stock slot 25 posts it
// through, which links it at the head of the instance's queue, so it runs right after the event whose
// write changed the value, before another event of the same time writes again: two writes at one time (Doomfist's regrown
// shell, 0xD0A n35 #53 + 1.0, and the shot that takes it, in one frame) are two changes, and the Previous (m_out_PreviousValue) is the
// first's value. Queued after them, the server's watch saw the value back where it was and no change at all (#7457 [1] from
// the shell before against the client's [1.0], p110_pingrb2 run at 300 ms, v1D21000A).
func TestAValueWatchSeesTwoChangesAtOneTimeApart(t *testing.T) {
	t.Parallel()
	c, inst := rigOn(t, &plainWorld{}, []int{0},
		node(0, 0, stuname.STUStatescriptStateWatch, `, "m_watchedVal": `+dynamicVar(10)+`, "m_out_PreviousValue": `+dynamicVar(11)))
	writeVar(inst, 10, 0)
	inst.State(0).Begin(0)
	target := expr.VarRef{Scope: expr.InstanceScope, ID: 10}
	at := c.FrameMS * 2
	inst.Post(&runtime.Event{Time: at, Kind: runtime.SetVar, Target: target, Value: 1})
	inst.Post(&runtime.Event{Time: at, Kind: runtime.SetVar, Target: target, Value: 0})
	c.RunFrame(2, nil)
	if got, ok := varOf(inst, 11).(expr.Array); !ok || len(got) != 1 || got[0] != 1 {
		t.Fatalf("the watch's Previous is %#v after #10 went 0 -> 1 -> 0 in two events at %d ms; want [1] (two changes, the second's old value)", varOf(inst, 11), at)
	}
}
