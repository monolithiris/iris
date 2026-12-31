// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// hideWorld keeps the Show or hide switches of other entities.
type hideWorld struct {
	runtime.BaseWorld
	hidden map[uint32]bool
}

func (w *hideWorld) SetHidden(entity uint32, hide bool) bool {
	if w.hidden == nil {
		w.hidden = map[uint32]bool{}
	}
	w.hidden[entity] = hide
	return true
}

// showOrHideRig is a Wait whose begin runs a Show or hide (STUStatescriptActionSetGameHideState) of the entity in var 21 (absent: GetOwner, as all
// 40 install nodes) with the hide bool in var 20, then sets var 50 to 1.
func showOrHideRig(t *testing.T, w runtime.World, target string) (*runtime.Component, *runtime.Instance) {
	t.Helper()
	return rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, stuname.STUStatescriptActionSetGameHideState, `, "m_hide": `+dynamicVar(20)+`, "m_forEntity": `+target+`, "m_outPlug": `+outPlugTo(2)),
		setVarThen(2, 50, 1, -1))
}

// Catches: Show or hide unregistered (it ran as a plain node and the entity
// it hides stayed in every body's way), the switch not kept after the action, or the out plug not followed.
func TestShowOrHideKeepsTheEntitysSwitch(t *testing.T) {
	t.Parallel()
	c, inst := showOrHideRig(t, &hideWorld{}, `{"$": "STUConfigVarGetOwner"}`)
	writeVar(inst, 20, true)
	inst.State(0).Begin(0)
	if !c.Hidden || !varIs(inst, 50, 1) {
		t.Fatalf("after a hide: hidden %v, plug followed %v", c.Hidden, varIs(inst, 50, 1))
	}
	inst.State(0).End(true)
	c.RunFrame(1, nil)
	if !c.Hidden {
		t.Fatal("the switch did not outlive the state that ran the action")
	}
	writeVar(inst, 20, false)
	inst.State(0).Begin(0)
	if c.Hidden {
		t.Fatal("a show left the entity hidden")
	}
}

// Another entity's switch goes to the world; an action that names no entity switches nothing (stock: the invalid id).
func TestShowOrHideOfAnotherEntityGoesToTheWorld(t *testing.T) {
	t.Parallel()
	w := &hideWorld{}
	c, inst := showOrHideRig(t, w, dynamicVar(21))
	writeVar(inst, 20, true)
	writeVar(inst, 21, expr.Entity{ID: bystander})
	inst.State(0).Begin(0)
	if c.Hidden || !w.hidden[bystander] || !varIs(inst, 50, 1) {
		t.Fatalf("own hidden %v, world %v, plug %v", c.Hidden, w.hidden, varIs(inst, 50, 1))
	}
}

// Catches: End for an entity / Change an entity run on the server as the
// Show or hide switch. Both cast the context's view to the local player's view and look the entity up in
// that view's table (+0x18), so the client switches them on its own view only; on the server the switch is also the not-solid
// flag (match/invisible.go), so running them would hide 0x19D5 (0xE45 n4) from every body. They only follow m_outPlug.
func TestLocalViewHideActionsLeaveTheSwitch(t *testing.T) {
	t.Parallel()
	w := &hideWorld{}
	c, inst := rigOn(t, w, []int{0, 3},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, "STUStatescriptActionHideEntity", `, "m_entity": {"$": "STUConfigVarGetOwner"}, "m_outPlug": `+outPlugTo(2)),
		setVarThen(2, 50, 1, -1),
		node(3, 1, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(4)),
		actionNode(4, stuname.STUStatescriptActionUnhideEntity, `, "m_entity": {"$": "STUConfigVarGetOwner"}, "m_outPlug": `+outPlugTo(5)),
		setVarThen(5, 51, 1, -1))
	inst.State(0).Begin(0)
	if c.Hidden || len(w.hidden) != 0 || !varIs(inst, 50, 1) {
		t.Fatalf("after End for an entity: hidden %v, world %v, plug followed %v", c.Hidden, w.hidden, varIs(inst, 50, 1))
	}
	c.Hidden = true
	inst.State(1).Begin(0)
	if !c.Hidden || len(w.hidden) != 0 || !varIs(inst, 51, 1) {
		t.Fatalf("after Change an entity: hidden %v, world %v, plug followed %v", c.Hidden, w.hidden, varIs(inst, 51, 1))
	}
}
