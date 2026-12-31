// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// Catches: a value watch (STUStatescriptStateWatch) that decides at its drain whether the value changed. The stock slot 25
// compares the watched value with the list the state saw (+0x1c0, count +0x1c8) at the write and posts its change
// only then; the drain writes that seen list into m_out_PreviousValue and follows
// m_onChangedPlug without comparing again, then takes the value it sees now. So a value that changes and comes back
// before the drain is a change on the client, its Previous the value seen before both writes; the server compared at the
// drain, found the value back and followed nothing.
func TestAValueWatchDecidesAtTheWriteThatTheValueChanged(t *testing.T) {
	t.Parallel()
	c, inst := rigOn(t, &plainWorld{}, []int{0},
		node(0, 0, stuname.STUStatescriptStateWatch, `, "m_watchedVal": `+dynamicVar(10)+`, "m_out_PreviousValue": `+dynamicVar(11)))
	writeVar(inst, 10, 0)
	inst.State(0).Begin(0)
	writeVar(inst, 10, 1) // two writes with no drain between: one change posted, the value back at the drain
	writeVar(inst, 10, 0)
	c.RunFrame(1, nil)
	if got, ok := varOf(inst, 11).(expr.Array); !ok || len(got) != 1 || got[0] != 0 {
		t.Fatalf("the watch's Previous is %#v after #10 went 0 -> 1 -> 0 before its drain; want [0] (the change posted at the first write, the seen value written)", varOf(inst, 11))
	}
}

// Catches: a value watch told of a write that leaves the value it saw. posts nothing when the value it reads equals
// its seen list, so no change follows.
func TestAValueWatchPostsNothingForAWriteOfTheValueItSaw(t *testing.T) {
	t.Parallel()
	c, inst := rigOn(t, &plainWorld{}, []int{0},
		node(0, 0, stuname.STUStatescriptStateWatch, `, "m_watchedVal": `+dynamicVar(10)+`, "m_out_PreviousValue": `+dynamicVar(11)))
	writeVar(inst, 10, 0)
	inst.State(0).Begin(0)
	writeVar(inst, 10, 0.0) // the same value as a float: a write the watch is told of (not Same), equal to what it saw
	c.RunFrame(1, nil)
	if got := varOf(inst, 11); got != nil {
		t.Fatalf("the watch's Previous is %#v after a write of the value it saw; want none", got)
	}
}
