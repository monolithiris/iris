// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// Catches a point finder whose instance registers no candidates never finishing: the snowball pile spawners (0xCD5 n3, def
// 0x1733) search at m_position (their own place) with no STUStatescriptStateRegisterEntitySpawnLocations; with no candidate the failure plug
// fired, the state stayed on and no pile was made. The point m_position names is the one found point.
func TestPointFinderWithNoRegistrationFindsItsPosition(t *testing.T) {
	t.Parallel()
	w := &placeWorld{at: map[uint32]float64{}}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, stuname.STUStatescriptStateAIPointFinder, `, "m_findSampleCount": `+intVar(1)+`, "m_maxSearchCount": `+intVar(300)+
			`, "m_position": `+dynamicVar(21)+`, "m_out_foundPoints": `+dynamicVar(22)))
	writeVar(inst, 21, expr.Vec3{X: -2, Y: 7, Z: -38})
	inst.State(0).Begin(0)
	got := inst.EvaluateRef(expr.Config{"$": "STUConfigVarDynamic", "m_identifier": 22, stuname.M_global: 0}, nil)
	if want := (expr.Array{expr.Vec3{X: -2, Y: 7, Z: -38}}); !expr.Same(got, want) {
		t.Fatalf("found %#v, want %#v", got, want)
	}
}
