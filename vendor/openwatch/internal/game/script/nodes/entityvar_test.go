// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// varWriterWorld writes the variables of one other entity.
type varWriterWorld struct {
	runtime.BaseWorld
	other   uint32
	written map[int]expr.Value
}

func (w *varWriterWorld) WriteEntityVar(entity uint32, id int, value expr.Value) bool {
	if entity != w.other {
		return false
	}
	w.written[id] = value
	return true
}

func (w *varWriterWorld) EntityVar(entity uint32, id int) expr.Value {
	if entity == w.other {
		return w.written[id]
	}
	return nil
}

// The write of another entity's variable goes to the world (0x0C90 pos 248: the settings' 0x5760 counted down), and one of the
// graph's own entity is SetVar's.
func TestTheEntityVariableWriteGoesToTheEntityItNames(t *testing.T) {
	t.Parallel()
	w := &varWriterWorld{other: 0x40000001, written: map[int]expr.Value{}}
	entryThen(t, w, actionNode(1, stuname.STUStatescriptActionCGLogicSetVar, `, "m_isAction": 1, "m_entity": `+dynamicVar(61)+`, "m_out_Var": `+
		entityVar(22368)+`, "m_value": `+intVar(4)), []runtime.VarValue{{Scope: expr.InstanceScope, ID: 61, Value: expr.Entity{ID: w.other}}})
	if got := expr.Int(w.written[22368]); got != 4 {
		t.Errorf("the other entity's variable: %v, want 4", w.written[22368])
	}
	inst := entryThen(t, w, actionNode(1, stuname.STUStatescriptActionCGLogicSetVar, `, "m_isAction": 1, "m_out_Var": `+dynamicVar(60)+`, "m_value": `+intVar(7)), nil)
	if !varIs(inst, 60, 7) {
		t.Errorf("the graph's own variable: %v, want 7", varOf(inst, 60))
	}
}
