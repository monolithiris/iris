// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/nodes"
)

// Catches: Set a priority giving the engine nothing, or other than its targets with the
// priority as an int, an order with no target, or not following its plug.
func TestSetAPriorityHandsItsTargetsAndPriority(t *testing.T) {
	t.Parallel()
	w := &orderWorld{}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, nodes.CharacterPriorityClass, `, "m_targets": `+dynamicVar(21)+`, "m_priority": `+intVar(2)+`, "m_outPlug": `+outPlugTo(2)),
		actionNode(2, nodes.CharacterPriorityClass, `, "m_targets": `+dynamicVar(22)+`, "m_priority": `+intVar(1)+`, "m_outPlug": `+outPlugTo(3)),
		setVarThen(3, 50, 1, -1))
	writeVar(inst, 21, expr.Array{expr.Entity{ID: bystander}})
	writeVar(inst, 22, expr.Array{})
	inst.State(0).Begin(0)
	if len(w.orders) != 1 || !varIs(inst, 50, 1) {
		t.Fatalf("the engine was given %+v; the plug followed %v", w.orders, varIs(inst, 50, 1))
	}
	o := w.orders[0]
	if ids := expr.Entities(o.Fields["m_targets"]); o.Class != nodes.CharacterPriorityClass || len(ids) != 1 || ids[0] != bystander || o.Fields["m_priority"] != 2 {
		t.Errorf("the order carries %+v", o)
	}
}
