// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// A BooleanSwitch's change tries its transitions in the same event: its slot 25 posts a timer event (type 1,
// param 1), and the dispatch of a timer of an active state runs the class's timer, then TryComplete (case 1:
// vt+0x90, vt+0x148). Here #6, which the transition reads, was set with no notice, and the write of #5 that wakes the switch
// also begins n3, whose begin clears #6: the switch's own event takes the transition before n3 begins.
func TestABooleanSwitchsChangeTriesItsTransitionsInTheSameEvent(t *testing.T) {
	t.Parallel()
	c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0, 1, 3},
		node(0, 0, "STUStatescriptStateBooleanSwitch", `, "m_condition": `+dynamicVar(5)+
			`, "m_transitionPlug": [{"$": "STUStatescriptOutputPlug", "links": [[2, "m_inPlug"]]}]`),
		node(1, 1, "STUStatescriptState", ``),
		node(2, -1, stuname.STUStatescriptCondition_Bool, `, "m_condition": `+dynamicVar(6)+
			`, "m_truePlug": {"$": "STUStatescriptOutputPlug", "links": [[1, "m_beginPlug"]]}`),
		node(3, 2, "STUStatescriptState", `, "m_onBeginPlug": `+outPlugTo(5)),
		node(4, -1, "STUStatescriptActionSetVar", `, "m_isAction": 1, "m_out_Var": `+dynamicVar(5)+`, "m_value": `+intVar(1)+
			`, "m_outPlug": {"$": "STUStatescriptOutputPlug", "links": [[3, "m_beginPlug"]]}`),
		setVarThen(5, 6, 0, -1))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	if !inst.State(0).Active {
		t.Fatalf("rig: the switch took its transition at its begin")
	}
	inst.FindVar(expr.InstanceScope, 6, true).SetBase(1)
	inst.RunNode(inst.Graph.Node(4), nil)
	c.RunFrame(2, nil)
	if !inst.State(2).Active || !varIs(inst, 6, 0) {
		t.Fatalf("rig: n3 did not begin and clear #6")
	}
	if inst.State(0).Active || !inst.State(1).Active {
		t.Errorf("switch on %v, its target on %v: the switch's change did not take its transition before n3 cleared #6",
			inst.State(0).Active, inst.State(1).Active)
	}
}
