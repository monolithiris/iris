// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// A stopwatch the server finishes (STUStatescriptStateWaitForServer with no m_predictFinish) whose m_onEndPlug begins a rewind
// (STUStatescriptStateHistoryRewinder) queues its finish where no owner frame carries it, and still ends at its due time and
// begins the rewind: a carried finish had the owner's client begin the rewind itself, and the next chunk's undo of that begin cut
// the history keeper's ring, so the chunk's own begin rewound twice as far (issue #286, Tracer's 0x1A n4 -> n1). A stopwatch
// whose end begins anything else still carries its finish (s178).
func TestAStopwatchWhoseEndBeginsARewindCarriesNoFinish(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		next    string
		carried bool
	}{
		{"a rewind", "STUStatescriptStateHistoryRewinder", false},
		{"another stopwatch", stuname.STUStatescriptStateWaitForServer, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, inst := rigOn(t, &fadeWorld{}, []int{0, 1},
				stateNode(0, stuname.STUStatescriptStateWaitForServer, `, "m_onEndPlug": `+plug(1)),
				stateNode(1, tt.next, `, "m_actualDuration": `+floatVar(10)+`, "m_transitionDuration": `+floatVar(10)))
			inst.State(0).Begin(0)
			carried := false
			for e := range inst.Timers {
				if e.State == inst.State(0) && e.Kind == runtime.StateOp && e.Op == runtime.Finish {
					carried = true
				}
			}
			if carried != tt.carried {
				t.Errorf("the finish rides in an owner frame: %v, want %v", carried, tt.carried)
			}
			c.RunFrame(1, nil)
			c.RunFrame(2, nil)
			if inst.State(0).Active || !inst.State(1).Active {
				t.Errorf("after its due time the stopwatch is on: %v, the state its end begins: %v; want off and on",
					inst.State(0).Active, inst.State(1).Active)
			}
		})
	}
}
