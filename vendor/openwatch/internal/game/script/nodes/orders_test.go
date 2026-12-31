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

// orderWorld keeps the engine orders it is given.
type orderWorld struct {
	runtime.BaseWorld
	orders []nodes.Order
}

func (w *orderWorld) Order(o nodes.Order) bool { w.orders = append(w.orders, o); return true }

// Catches: the server-only order actions (no client code) telling the engine nothing, or not following their plug: the
// communication action STUStatescriptMakeAISound hands its position and its plain kind, and an InstanceEvent its targets and values.
func TestTheOrderActionsHandTheEngineTheirFields(t *testing.T) {
	t.Parallel()
	w := &orderWorld{}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, stuname.STUStatescriptMakeAISound, `, "m_location": `+dynamicVar(20)+`, "m_soundType": 2, "m_outPlug": `+outPlugTo(2)),
		actionNode(2, stuname.STUStatescriptActionInstanceEvent, `, "m_targets": `+dynamicVar(21)+`, "m_eventValues": [{"m_eventValue": `+intVar(5)+`}]`+
			`, "m_outPlug": `+outPlugTo(3)),
		setVarThen(3, 50, 1, -1))
	writeVar(inst, 20, expr.Vec3{X: 1, Y: 2, Z: 3})
	writeVar(inst, 21, expr.Array{expr.Entity{ID: bystander}})
	inst.State(0).Begin(0)
	if len(w.orders) != 2 || !varIs(inst, 50, 1) {
		t.Fatalf("the engine was given %+v; the plug followed %v", w.orders, varIs(inst, 50, 1))
	}
	note, event := w.orders[0], w.orders[1].Event
	if note.Class != stuname.STUStatescriptMakeAISound || note.Fields[stuname.M_location] != (expr.Vec3{X: 1, Y: 2, Z: 3}) || note.Fields[stuname.M_soundType] != 2 {
		t.Errorf("the communication order carries %+v", note)
	}
	if event == nil || len(event.Targets) != 1 || event.Targets[0] != bystander || len(event.Values) != 1 || expr.Int(event.Values[0]) != 5 {
		t.Errorf("the instance event carries %+v", event)
	}
}

// Catches: the use of an unlock (STUStatescriptActionUXTelemetryUnlockUseEvent) and the pawn's permissions (STUStatescriptActionAIDisableStrategicSystems) telling the engine nothing: each hands
// its evaluated fields, the permissions' booleans as they are, and follows its plug.
func TestTheUnlockUseAndThePermissionsHandTheEngineTheirFields(t *testing.T) {
	t.Parallel()
	w := &orderWorld{}
	_, inst := rigOn(t, w, []int{0},
		node(0, 0, "STUStatescriptStateWait", `, "m_onBeginPlug": `+outPlugTo(1)),
		actionNode(1, stuname.STUStatescriptActionUXTelemetryUnlockUseEvent, `, "m_unlock": `+intVar(4242)+`, "m_outPlug": `+outPlugTo(2)),
		actionNode(2, stuname.STUStatescriptActionAIDisableStrategicSystems, `, "m_hintVolumes": `+boolVar(1)+`, "m_goals": `+boolVar(0)+`, "m_outPlug": `+outPlugTo(3)),
		setVarThen(3, 50, 1, -1))
	inst.State(0).Begin(0)
	if len(w.orders) != 2 || !varIs(inst, 50, 1) {
		t.Fatalf("the engine was given %+v; the plug followed %v", w.orders, varIs(inst, 50, 1))
	}
	use, rights := w.orders[0], w.orders[1]
	if use.Class != stuname.STUStatescriptActionUXTelemetryUnlockUseEvent || expr.Int(use.Fields["m_unlock"]) != 4242 {
		t.Errorf("the unlock's use carries %+v", use)
	}
	if rights.Class != stuname.STUStatescriptActionAIDisableStrategicSystems || !expr.Truthy(rights.Fields[stuname.M_hintVolumes]) || expr.Truthy(rights.Fields[stuname.M_goals]) {
		t.Errorf("the permissions carry %+v", rights)
	}
}
