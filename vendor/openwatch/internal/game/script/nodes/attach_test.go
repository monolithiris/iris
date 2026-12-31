// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// carrierWorld counts the bodies an Attach holds (nodes.Carrier).
type carrierWorld struct {
	runtime.BaseWorld
	carried int
}

func (w *carrierWorld) Carry(_ uint32, on bool) bool {
	if on {
		w.carried++
	} else {
		w.carried--
	}
	return true
}

// An Attach that is on holds its owner to the parent its m_parentEntity names, at the offset m_parentOffset (+0x108) and facing the
// parent's yaw plus m_overrideYawInDegreesPS degrees, as the configure
// reads them, and counts the hold for the world while it is on.
func TestAnAttachHoldsItsOwnerAtTheOffsetAndTheYaw(t *testing.T) {
	t.Parallel()
	w := &carrierWorld{}
	c, inst := rigOn(t, w, []int{0}, stateNode(0, stuname.STUStatescriptStateAttach, `, "m_parentEntity": `+dynamicVar(7)+
		`, "m_parentOffset": {"$": "STUConfigVarVec3", "m_value": {"$": "teVec3", "X": 0, "Y": 1.6, "Z": -0.6}}`+
		`, "m_overrideYawInDegreesPS": `+floatVar(90)))
	writeVar(inst, 7, expr.Entity{ID: bystander})
	inst.State(0).Begin(0)
	got := nodes.ActiveAttachments(c)
	want := nodes.Attachment{Parent: bystander, Offset: expr.Vec3{X: 0, Y: float64(float32(1.6)), Z: float64(float32(-0.6))}, Yaw: 90, Turns: true}
	if len(got) != 1 || got[0] != want || w.carried != 1 {
		t.Fatalf("the attach holds %+v (carried %d), want %+v carried once", got, w.carried, want)
	}
	inst.State(0).End(true)
	if len(nodes.ActiveAttachments(c)) != 0 || w.carried != 0 {
		t.Fatalf("the ended attach still holds (carried %d)", w.carried)
	}
}
