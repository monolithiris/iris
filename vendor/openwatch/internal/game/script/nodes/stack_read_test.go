// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
)

// Catches: a graph's read of a Stack's variable answering the m_value pushed at the last dependency change. The client reads
// the entry's m_value at the read: Brigitte's flail angle #7092 (0x1248 Stack n109, -15 + 30 * #154^2) followed the chase
// #154 of the same TrackTargets scan (scanprobe, Brigitte_primary 20261114-031022), the server's lagged a frame.
func TestAStackReadEvaluatesItsValueNow(t *testing.T) {
	t.Parallel()
	_, inst := rigOn(t, &runtime.BaseWorld{}, []int{0},
		node(0, 0, "STUStatescriptStateStack", `, "m_out_Var": `+dynamicVar(20)+`, "m_value": `+dynamicVar(10)))
	inst.FindVar(0, 10, true).SetBase(3.0)
	inst.State(0).Begin(0)
	inst.FindVar(0, 10, true).SetBase(5.0) // no change event: a chase moved since the push
	got := inst.Evaluate(inst.State(0).Node.Fields["m_out_Var"], nil)
	if expr.Float(got) != 5 {
		t.Fatalf("read of #20: %v, want #10's 5 now", got)
	}
}
