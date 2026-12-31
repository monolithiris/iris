// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import "testing"

// sectionGateRig is a STUStatescriptStateProxyExit (state 0, number 107) whose m_exitSubgraphPlug leads to state 1 and to a SetVar of #5 = 7 (n2), on
// an instance of the given section.
func sectionGateRig(t *testing.T, section int) (on func() bool, set func() bool, end func()) {
	t.Helper()
	plug := `, "m_proxyUniqueID": 107, "m_exitSubgraphPlug": {"$": "STUStatescriptOutputPlugSubgraph", "links": [[1, "m_beginPlug"], [2, "m_inPlug"]], "m_subgraphStateIndices": [1]}`
	c, inst := rigOn(t, nil, []int{0, 1}, stateNode(0, "STUStatescriptStateProxyExit", plug), stateNode(1, "STUStatescriptState", ""),
		setVarThen(2, 5, 7, -1))
	inst.Section = section
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if !inst.State(0).Active {
		t.Fatal("the gate did not begin")
	}
	return func() bool { return inst.State(1).Active }, func() bool { return varIs(inst, 5, 7) },
		func() { inst.State(0).End(false); c.RunFrame(2, nil) }
}

// Catches STUStatescriptStateProxyExit run as a plain state (its plug never taken) or its section compare inverted: the client's OnEnter
// follows m_exitSubgraphPlug only in an instance whose section (+8) is not m_proxyUniqueID, and its OnEnd exits it.
func TestSectionGateFollowsItsPlugOutsideItsSection(t *testing.T) {
	t.Parallel()
	on, set, end := sectionGateRig(t, 0)
	if !on() || !set() {
		t.Fatalf("whole graph: plug state on %v, SetVar ran %v; want both", on(), set())
	}
	end()
	if on() {
		t.Fatal("the gate ended and the state its plug began is still on")
	}
	on, set, _ = sectionGateRig(t, 107)
	if on() || set() {
		t.Fatalf("section 107: plug state on %v, SetVar ran %v; want neither (the client's relay path instead)", on(), set())
	}
}
