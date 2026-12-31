// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import "testing"

// Catches: "Use a setting" STUStatescriptStatePackage run as a stub, its sub-graph m_packageSubgraphPlug never begun. Stock begin asks for the
// asset m_concept and puts the state on its update list; the update follows m_packageSubgraphPlug once the asset is resident (on
// the server, the first update after the begin) and the end ends that sub-graph. Without an asset (0) nothing follows.
func TestUseASettingBeginsItsSubgraphOnceItsAssetIsThere(t *testing.T) {
	t.Parallel()
	asset := `, "m_concept": {"$": "STUConfigVarIdentifier", "m_identifier": "0x01C0000000001A66"}`
	for _, tc := range []struct {
		name   string
		fields string
		want   bool
	}{{"asset", asset, true}, {"none", "", false}} {
		c, inst := rigOn(t, &fadeWorld{}, []int{0, 1}, stateNode(0, "STUStatescriptStatePackage", tc.fields+`, "m_packageSubgraphPlug": `+subgraphPlug(1)),
			stateNode(1, "STUStatescriptStateWaitForServer", `, "m_actualDuration": `+floatVar(10)))
		inst.State(0).Begin(0)
		if inst.State(1).Active {
			t.Fatalf("%s: the sub-graph began with the state, before its asset is resident", tc.name)
		}
		c.RunFrame(1, nil)
		c.RunFrame(2, nil)
		if got := inst.State(1).Active; got != tc.want {
			t.Fatalf("%s: sub-graph on %v after the update, want %v", tc.name, got, tc.want)
		}
		inst.State(0).End(false)
		c.RunFrame(3, nil)
		if inst.State(1).Active {
			t.Errorf("%s: the sub-graph is still on after the end", tc.name)
		}
	}
}
