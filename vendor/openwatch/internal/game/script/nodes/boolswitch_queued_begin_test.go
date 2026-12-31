// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// A BooleanSwitch sees a variable set true and cleared by a state begin the same chain queued after it: the stock write
// calls the watcher's slot 25 at once,
// and the BooleanSwitch's slot 25 posts its one kind-1 event then, before the begin the chain's plug queues;
// the drain (slot 14 -> slot 18) reads the condition while it is still true. Wrecking Ball's claw end writes #435 and its
// onEnd plug begins 0x14E4 n3 -> n96, whose chain clears #435 (n90): n66 must still push #15250 (ds14).
func TestABooleanSwitchSeesAVariableClearedByAQueuedBegin(t *testing.T) {
	t.Parallel()
	c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0, 1, 4},
		node(0, 0, "STUStatescriptStateBooleanSwitch", `, "m_condition": `+dynamicVar(435)+`, "m_onTruePlug": `+outPlugTo(2)),
		node(1, 1, stuname.STUStatescriptStateDefer, `, "m_scope": 0, "m_onDeferredPlug": `+outPlugTo(3)),
		setVarThen(2, 5, 1, -1),
		node(3, -1, "STUStatescriptActionSetVar", `, "m_isAction": 1, "m_out_Var": `+dynamicVar(435)+`, "m_value": `+intVar(1)+
			`, "m_outPlug": {"$": "STUStatescriptOutputPlug", "links": [[4, "m_beginPlug"]]}`),
		node(4, 2, "STUStatescriptState", `, "m_onBeginPlug": `+outPlugTo(5)),
		setVarThen(5, 435, 0, -1))
	inst.State(0).Begin(0)
	c.RunFrame(1, nil)
	inst.State(1).Begin(0)
	c.RunFrame(2, nil)
	c.RunFrame(3, nil)
	if !inst.State(2).Active || !varIs(inst, 435, 0) {
		t.Fatalf("rig: the queued begin did not clear #435 (state on %v)", inst.State(2).Active)
	}
	if !varIs(inst, 5, 1) {
		t.Errorf("the switch never saw #435 true: its re-check came after the queued begin")
	}
}
