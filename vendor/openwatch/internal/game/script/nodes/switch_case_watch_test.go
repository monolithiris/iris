// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/stu/stuname"
)

// Catches a Switch that watches its m_switchValue but not its cases' m_value. The client's match evaluates each case's
// value by the same call as the switch value (the config var's slot +40 with the state), so a write to a variable a case reads
// re-picks it. Busan's point platform (graph 0x123F n19) switches on the constant true over cases that read #12615: on a server that
// did not watch them it held its first case for the whole match, its walls sunk in the floor while the clients raised them.
func TestASwitchRepicksWhenAVariableItsCasesReadChanges(t *testing.T) {
	t.Parallel()
	cases := `, "m_switchValue": ` + intVar(1) + `, "m_caseSubgraphPlugs": [` +
		`{"$": "STUStatescriptOutputPlugCaseSubgraph", "links": [[1, "m_beginPlug"]], "m_value": ` + dynamicVar(5) + `, "m_subgraphStateIndices": [1]},` +
		`{"$": "STUStatescriptOutputPlugCaseSubgraph", "links": [[2, "m_beginPlug"]], "m_value": ` + dynamicVar(6) + `, "m_subgraphStateIndices": [2]}]`
	c, inst := rigOn(t, nil, []int{0, 1, 2},
		node(0, 0, stuname.STUStatescriptStateSwitch, cases),
		node(1, 1, "STUStatescriptState", ``),
		node(2, 2, "STUStatescriptState", ``),
		setVarThen(3, 5, 1, 4),
		setVarThen(4, 6, 0, -1),
		setVarThen(5, 5, 0, 6),
		setVarThen(6, 6, 1, -1))
	inst.RunNode(inst.Graph.Node(3), nil)
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if !inst.State(1).Active || inst.State(2).Active {
		t.Fatalf("with #5 = 1: cases %v %v, want the first", inst.State(1).Active, inst.State(2).Active)
	}
	inst.RunNode(inst.Graph.Node(5), nil)
	c.RunFrame(2, nil)
	if inst.State(1).Active || !inst.State(2).Active {
		t.Errorf("with #6 = 1: cases %v %v, want the second: the switch did not pick again", inst.State(1).Active, inst.State(2).Active)
	}
}
