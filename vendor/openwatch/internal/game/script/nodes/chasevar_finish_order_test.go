// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/runtime"
)

// A chase that arrives finishes before a BooleanSwitch on its variable re-checks: the client queues the finish inside the
// arrival and the variable takes the value at the property guard's end,
// so the switch's re-check runs after the finish and the chase's onFinished plug runs. Genji's Dragonblade 0x317: n6 chases
// #215 to 0, finishes into n82 (the sheathe) while n5 (#215 > 0) ends the subgraph n6 is in.
func TestAChaseArrivalFinishesBeforeTheSwitchOnItsVariable(t *testing.T) {
	t.Parallel()
	for _, rate := range []string{floatVar(1), `{"$": "STUConfigVarDynamic", "m_identifier": 9, "m_global": 0}`} {
		c, inst := rigOn(t, &runtime.BaseWorld{}, []int{0, 1},
			node(0, 0, "STUStatescriptStateBooleanSwitch", `, "m_condition": `+dynamicVar(215)+`, "m_trueSubgraphPlug": `+subgraphPlug(1)),
			node(1, 1, "STUStatescriptStateChaseVar", `, "m_out_Var": `+dynamicVar(215)+`, "m_destination": `+floatVar(0)+
				`, "m_rate": `+rate+`, "m_onFinishedPlug": `+outPlugTo(2)),
			setVarThen(2, 5, 1, -1))
		writeVar(inst, 9, 1.0)
		writeVar(inst, 215, 0.05)
		inst.State(0).Begin(0)
		for f := 1; f < 10; f++ {
			c.RunFrame(f, nil)
		}
		if inst.State(1).Active {
			t.Fatalf("rate %s: the chase never arrived", rate)
		}
		if !varIs(inst, 5, 1) {
			t.Errorf("rate %s: the switch ended the chase before its finish: onFinished never ran", rate)
		}
	}
}
