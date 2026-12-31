// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// valueLink is STUStatescriptStateTimeInArray (server-only, in the ball mode's graph 0x1203): while it is on its output variable m_out_Time holds the
// value m_value evaluates to (the client's begin links the output slot with a value and clears its time to -1; a
// variable m_value reads is watched). HYPOTHESIS for the value: the data's one use writes (m_array > 0) into the
// variable under a BooleanSwitch on m_array, so it is a derived flag; m_defaultTime (a rate or a delay) is never set.
type valueLink struct {
	runtime.Base
	v     *runtime.Var
	value expr.Value
}

func (l *valueLink) OnBegin() {
	l.v = nil
	target, ok := expr.Lvalue(l.Field(stuname.M_out_Time))
	if !ok {
		return
	}
	l.v = l.Inst.FindVar(target.Scope, target.ID, true)
	l.value = l.valueNow()
	l.Link(target, 0, 0, true, false)
}

func (l *valueLink) DependencyChanged() {
	if l.v == nil {
		return
	}
	value := l.valueNow()
	if !expr.Same(value, l.value) {
		before := l.v.Value()
		l.value = value
		l.Inst.Changed(l.v, before)
	}
}

func (l *valueLink) valueNow() expr.Value {
	if cfg := l.Field("m_value"); cfg != nil {
		return l.Evaluate(cfg, true)
	}
	return nil
}

func (l *valueLink) OnEnd(finished bool) {
	if l.v != nil {
		v := l.v
		l.v = nil
		l.Unlink(v, false)
	}
}

func (l *valueLink) Output(slot int) expr.Value { return l.value }

func registerValueLink(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &valueLink{Base: runtime.Base{State: s}} }, stuname.STUStatescriptStateTimeInArray)
}
