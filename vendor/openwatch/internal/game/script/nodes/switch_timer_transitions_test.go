// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// A Switch's re-pick and a Watch's change are timers too, linked at the head of the queue: their slot 25 (Switch,
// Watch) builds a kind-1 event, param 1, and links it through; the timer's dispatch then tries
// the state's transitions. As in the BooleanSwitch test, #6, which the transition reads, was set with no
// notice, and the write of #5 that wakes the state also begins n3, whose begin clears #6.
func TestASwitchsAndAWatchsChangeTryTheirTransitionsInTheSameEvent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ class, field string }{
		{stuname.STUStatescriptStateSwitch, "m_switchValue"},
		{stuname.STUStatescriptStateWatch, stuname.M_watchedVal},
	} {
		c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0, 1, 3},
			node(0, 0, tc.class, `, "`+tc.field+`": `+dynamicVar(5)+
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
			t.Fatalf("%s rig: the state took its transition at its begin", tc.class)
		}
		inst.FindVar(expr.InstanceScope, 6, true).SetBase(1)
		inst.RunNode(inst.Graph.Node(4), nil)
		c.RunFrame(2, nil)
		if !inst.State(2).Active || !varIs(inst, 6, 0) {
			t.Fatalf("%s rig: n3 did not begin and clear #6", tc.class)
		}
		if inst.State(0).Active || !inst.State(1).Active {
			t.Errorf("%s on %v, its target on %v: its change did not take its transition before n3 cleared #6", tc.class,
				inst.State(0).Active, inst.State(1).Active)
		}
	}
}
