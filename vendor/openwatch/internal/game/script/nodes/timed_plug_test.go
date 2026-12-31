// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/stu/stuname"
)

// A timed stage (STUStatescriptStateWaitForServer) begins the states its plug m_predictionSubgraphPlug links at its begin and stops them at its end (the
// client's begin follows the node's +0x120 through; its end stops the plug's states).
func TestATimedStageRunsItsPlugWhileOn(t *testing.T) {
	t.Parallel()
	fields := `, "m_actualDuration": ` + floatVar(10) + `, "m_predictionSubgraphPlug": ` + subgraphPlug(1)
	c, inst := rigOn(t, &fadeWorld{}, []int{0, 1}, stateNode(0, stuname.STUStatescriptStateWaitForServer, fields),
		stateNode(1, stuname.STUStatescriptStateWaitForServer, `, "m_actualDuration": `+floatVar(10)))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if !inst.State(1).Active {
		t.Fatal("the plug's state did not begin with the timed stage")
	}
	inst.State(0).End(false)
	c.RunFrame(2, nil)
	if inst.State(1).Active {
		t.Error("the plug's state is still on after the timed stage ended")
	}
}
