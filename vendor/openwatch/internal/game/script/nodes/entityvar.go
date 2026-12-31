// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/graph"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// EntityVarWriter is a world that can write a variable of an entity other than the graph's own.
type EntityVarWriter interface {
	// WriteEntityVar sets variable id of the entity to value; false when the entity is not one it can write.
	WriteEntityVar(entity uint32, id int, value expr.Value) bool
}

func registerEntityVars(r *runtime.Registry) {
	r.Handler(writeEntityVar, stuname.STUStatescriptActionCGLogicSetVar)
}

// writeEntityVar is STUStatescriptActionCGLogicSetVar, after commit c6a7e5c6 (nodes/orders.go): m_value goes into the
// variable m_out_Var of the entity m_entity (with m_index an element of a list, with m_key an entry of a map); then m_outPlug.
// For the graph's own entity, or none named, it is SetVar's write; another entity's variable is written by the world when it
// can. MEASURED (d36): one node, the controller's 0x0C90 pos 248, which counts the mode entity's (the settings,
// STUConfigVarGetMasterEntity) 0x5760 down by one; the match phase graph 0x0CBB counts the same variable up (pos 127) and compares it
// (pos 124), as the controller does (pos 212). CODE: no class of its own was verified in client behavior; HYPOTHESIS (gap-ported-node-readings) that the server
// writes the variable, which the mode entity's frames then carry (refuted by a recorded client whose mode entity's 0x5760
// moves while no server frame changes it). An indexed or keyed write of another entity's variable (none in the data) is
// logged and not made.
func writeEntityVar(inst *runtime.Instance, node *graph.Node, caller *runtime.State) bool {
	value := inst.EvalFieldOf(node.Class, node.Fields, "m_value", nil, false)
	entity := inst.Comp.Entity
	if cfg := node.Fields["m_entity"]; cfg != nil {
		if e := expr.ToEntity(inst.Evaluate(cfg, nil)); expr.ValidEntity(e) {
			entity = e
		}
	}
	target, ok := expr.Lvalue(node.Fields["m_out_Var"])
	if !ok { // a variable named by a computed index (Workshop variables, OpEntityVarByIndex): its entity is the expression's
		var named uint32
		if named, target, ok = expr.IndexedEntityVar(node.Fields["m_out_Var"], inst.Context(nil)); ok && expr.ValidEntity(named) {
			entity = named
		}
		if ok && entity == inst.Comp.Entity {
			inst.Write(target, true, value)
			inst.Follow(node, "m_outPlug", nil)
			return true
		}
	}
	switch {
	case entity == inst.Comp.Entity:
		store(inst, node.Fields["m_out_Var"], value, node.Fields["m_index"], node.Fields["m_key"])
	case !ok:
	case node.Fields["m_index"] != nil || node.Fields["m_key"] != nil:
		inst.Warn(node).Once(node.Class, "an indexed or keyed write of another entity's variable %d is not made", target.ID)
	default:
		if w, isWriter := inst.Comp.World.(EntityVarWriter); !isWriter || !w.WriteEntityVar(entity, target.ID, value) {
			inst.Warn(node).Once(node.Class, "the variable %d of entity %08X is not one the world writes", target.ID, entity)
		}
	}
	inst.Follow(node, "m_outPlug", nil)
	return true
}
