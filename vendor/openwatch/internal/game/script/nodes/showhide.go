// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// showOrHideClass is the Show or hide action. The execute reads
// m_hide (+0x98) as a bool and the entity m_forEntity (+0x90; absent: the invalid
// id, so nothing is switched), resolves the entity and calls (entity, hide): that sets byte +0x24e bit 0 to the bool
// and, when the byte's visibility bits change, hides or shows the entity and its children (+0x298,
// next +0x290). It is the same bit and the same setter as the Set Invisible state's not-solid switch m_hideModel (
// , match/invisible.go), but the action leaves it as it put it: it stays until another Show or hide writes it. The
// execute returns 1: the out plug follows.
//
// All 40 nodes in the install name GetOwner (STUConfigVarGetOwner), the script's own entity, so the server keeps the switch on the
// component (runtime.Component.Hidden); an entity other than the component's own goes to a world that takes it (HideWorld).
const (
	showOrHideClass  = stuname.STUStatescriptActionSetGameHideState
	showOrHideEntity = stuname.M_forEntity
	showOrHideHide   = stuname.M_hide
)

// HideWorld is a world that keeps the Show or hide switch of entities other than the script's own (true: it took it).
type HideWorld interface {
	SetHidden(entity uint32, hide bool) bool
}

func registerShowHide(r *runtime.Registry) {
	r.Handler(showOrHide, showOrHideClass)
}

func showOrHide(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	defer inst.Follow(node, "m_outPlug", nil)
	cfg := node.Fields[showOrHideEntity]
	if cfg == nil {
		return true
	}
	entity := expr.ToEntity(inst.Evaluate(cfg, nil))
	if !expr.ValidEntity(entity) {
		return true
	}
	hide := false
	if h := node.Fields[showOrHideHide]; h != nil {
		hide = expr.Truthy(inst.Evaluate(h, nil))
	}
	if entity == inst.Comp.Entity {
		inst.Comp.Hidden = hide
		return true
	}
	if w, ok := inst.Comp.World.(HideWorld); ok && w.SetHidden(entity, hide) {
		return true
	}
	inst.Comp.Warn().Once(showOrHideClass+"/other", "node class %s on another entity is not kept: no world takes it", showOrHideClass)
	return true
}
