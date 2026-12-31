// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/stu/stuname"
)

// flagPickRig is a STUStatescriptStateProductSwitch over two cases (to states 1 and 2) whose m_product are first and second, and a default
// plug m_defaultSubgraphPlug to state 3.
func flagPickRig(t *testing.T, first, second int) func(int) bool {
	t.Helper()
	cases := `, "m_caseSubgraphPlugs": [` +
		`{"$": "STUStatescriptOutputPlugProductCaseSubgraph", "links": [[1, "m_beginPlug"]], "m_product": ` + itoa(first) + `, "m_subgraphStateIndices": [1]},` +
		`{"$": "STUStatescriptOutputPlugProductCaseSubgraph", "links": [[2, "m_beginPlug"]], "m_product": ` + itoa(second) + `, "m_subgraphStateIndices": [2]}]` +
		`, "m_defaultSubgraphPlug": {"$": "STUStatescriptOutputPlugSubgraph", "links": [[3, "m_beginPlug"]]}`
	c, inst := rigOn(t, nil, []int{0, 1, 2, 3}, stateNode(0, stuname.STUStatescriptStateProductSwitch, cases), stateNode(1, "STUStatescriptState", ""),
		stateNode(2, "STUStatescriptState", ""), stateNode(3, "STUStatescriptState", ""))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if !inst.State(0).Active {
		t.Fatal("the pick did not begin")
	}
	return func(s int) bool { return inst.State(s).Active }
}

func itoa(v int) string { return string(rune('0' + v)) }

// Catches STUStatescriptStateProductSwitch running as a plain node (no case taken) or picking by a watched value: stock begin takes
// through the first case whose m_product (STUStatescriptOutputPlugProductCaseSubgraph +0x30) is 1, else the plug m_defaultSubgraphPlug (+0xf8).
func TestFlagPickTakesTheFirstCaseMarkedOne(t *testing.T) {
	t.Parallel()
	on := flagPickRig(t, 2, 1)
	if on(1) || !on(2) || on(3) {
		t.Fatalf("cases 2,1: active %v %v %v, want only the second case", on(1), on(2), on(3))
	}
	on = flagPickRig(t, 1, 1)
	if !on(1) || on(2) || on(3) {
		t.Fatalf("cases 1,1: active %v %v %v, want only the first case", on(1), on(2), on(3))
	}
	on = flagPickRig(t, 2, 0) // the data's own values (front-end graph 0x41C): no case is 1
	if on(1) || on(2) || !on(3) {
		t.Fatalf("cases 2,0: active %v %v %v, want only the default plug", on(1), on(2), on(3))
	}
}
