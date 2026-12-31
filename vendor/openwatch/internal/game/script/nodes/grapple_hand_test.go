// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/guidname"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// posedHookWorld poses the hook's hand: the hard point 0x55 under the alias 0x3B is at hand; it records what it was asked.
// After commit 291b9d74 (motion_held_test.go).
type posedHookWorld struct {
	hookWorld
	hand  expr.Vec3
	asked [][2]uint64
	sets  [][]uint64
}

func (w *posedHookWorld) PosedNodeInWorld(entity uint32, node uint64, sets []uint64, alias, category uint64) (expr.Vec3, bool) {
	w.asked = append(w.asked, [2]uint64{node, alias})
	w.sets = append(w.sets, sets)
	if node != guidname.HardPointHand || alias != guidname.AnimHookThrow {
		return expr.Vec3{}, false
	}
	return w.hand, true
}

// handRig is hookRig's grapple with the hand's hard point 0x55 and a subgraph that begins the state 1, which plays the throw's
// alias 0x3B; the component's own model set is 0x2A and an applied set 0x99 sits in slot 2.
func handRig(t *testing.T, w runtime.World, hardPoint bool) (*runtime.Component, *runtime.Instance) {
	t.Helper()
	fields := `, "m_speed": ` + floatVar(40) + `, "m_maxDistance": ` + floatVar(20) + `, "m_out_Pos": ` + dynamicVar(hookHead) +
		`, "m_out_VisualPos": ` + dynamicVar(hookHook) + `, "m_out_TravelDir": ` + dynamicVar(hookDir) +
		`, "m_subgraphPlug": {"$": "STUStatescriptOutputPlugSubgraph", "links": [[1, "m_beginPlug"]]}`
	if hardPoint {
		fields += `, "m_sourceHardPoint": {"$": "STUConfigVarHardPoint", "m_hardPoint": "0x0DC0000000000055", "m_resourceKey": null}`
	}
	c, inst := rigOn(t, w, []int{0, 1}, stateNode(0, stuname.STUStatescriptStateExtender, fields),
		stateNode(1, "STUStatescriptStateAnim", animOf(guidname.AnimHookThrow, 0)))
	c.AnimSets[0], c.AnimSets[2] = guidname.SetWidowmakerBlend, guidname.SetHanzoBow
	inst.State(0).Begin(0)
	if !inst.State(0).Active {
		t.Fatal("the grapple did not begin")
	}
	return c, inst
}

// The flying head (m_out_VisualPos) sets out from the hand: the hard point m_sourceHardPoint posed under the clip of the Anim state the
// grapple's subgraph begins, as the world gives it, the alias looked up in the applied sets before the model's own; the head
// variable stays the throw's start (the eye), which the casts run from.
func TestTheHooksFlyingHeadSetsOutFromThePosedHand(t *testing.T) {
	t.Parallel()
	hand := expr.Vec3{X: -0.09, Y: 1.2, Z: 0.4} // in front of the eye (0, 1.5, 0) looking along +z
	w := &posedHookWorld{hand: hand}
	_, inst := handRig(t, w, true)
	if len(w.asked) != 1 || w.asked[0] != [2]uint64{guidname.HardPointHand, guidname.AnimHookThrow} {
		t.Fatalf("the world was asked %X, want the hard point 0x55 under the alias 0x3B once", w.asked)
	}
	if got := w.sets[0]; len(got) != 2 || got[0] != guidname.SetHanzoBow || got[1] != guidname.SetWidowmakerBlend {
		t.Errorf("the sets looked in are %X, want the applied 0x99 before the model's own 0x2A", got)
	}
	if !vecNear(varOf(inst, hookHook), hand) {
		t.Errorf("the flying head after the begin is %v, want the hand %v", varOf(inst, hookHook), hand)
	}
	if !vecNear(varOf(inst, hookHead), hookEye) {
		t.Errorf("the head after the begin is %v, want the eye (the casts run from it)", varOf(inst, hookHead))
	}
}

// A grapple that names no hard point asks the world nothing and starts the flying head at the throw's start.
func TestAHookWhoseHandCannotBePosedStartsAtTheEye(t *testing.T) {
	t.Parallel()
	w := &posedHookWorld{hand: expr.Vec3{X: 5}}
	_, inst := handRig(t, w, false)
	if len(w.asked) != 0 {
		t.Errorf("a grapple with no hard point asked the world for %X", w.asked)
	}
	if !vecNear(varOf(inst, hookHook), hookEye) {
		t.Errorf("the flying head after the begin is %v, want the eye", varOf(inst, hookHook))
	}
}
