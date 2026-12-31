// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package nodes

import (
	"openwatch/internal/game/script/data"
	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/runtime"
	"openwatch/internal/game/stu/stuname"
)

// The code values, after commit 02f3128c (nodes/codevalues.go): a state with a list m_values of
// {m_identifier, m_value} (STUStatescriptForCodeValue) hands each value to the engine's code under its identifier while it is
// on. The engine asks for the ones it reads with
// CodeValueOf. Three classes carry the list: STUStatescriptStateForCodeSynced (the plain one), STUStatescriptStateForCodeUnsynced and STUStatescriptStateForProbe (the same list with
// fields the engine's reads do not need). HYPOTHESIS for the use (gap-engine-orders): no reader of the server's is known.

func registerCodeValues(r *runtime.Registry) {
	r.State(func(s *runtime.State) runtime.Hooks { return &codeValues{Base: runtime.Base{State: s}} },
		stuname.STUStatescriptStateForCodeSynced, stuname.STUStatescriptStateForCodeUnsynced, stuname.STUStatescriptStateForProbe)
}

type codeValues struct {
	runtime.Base
}

// CodeValue is one value a state hands the engine.
type CodeValue struct {
	State      *runtime.State
	Identifier uint64
	Value      expr.Value
}

// values are the state's entries, evaluated now.
func (c *codeValues) values() []CodeValue {
	var out []CodeValue
	for _, item := range data.Lst(c.Field("m_values")) {
		entry, ok := item.(data.Object)
		if !ok {
			continue
		}
		out = append(out, CodeValue{State: c.State, Identifier: data.GUID(entry["m_identifier"]),
			Value: c.Evaluate(entry["m_value"], false)})
	}
	return out
}

// CodeValuesOf are the values the component's states that are on hand the engine, in creation order.
func CodeValuesOf(comp *runtime.Component) []CodeValue {
	if comp == nil {
		return nil
	}
	var out []CodeValue
	for _, inst := range comp.Instances() {
		if inst.Stopped {
			continue
		}
		for _, state := range inst.States() {
			if !state.Active {
				continue
			}
			if cv, ok := stateOf[*codeValues](state); ok {
				out = append(out, cv.values()...)
			}
		}
	}
	return out
}

// CodeValueOf is the value a state of the component that is on hands the engine under an identifier: the last one written
// (later instances and states win), false when none does.
func CodeValueOf(comp *runtime.Component, identifier uint64) (expr.Value, bool) {
	var found expr.Value
	ok := false
	for _, cv := range CodeValuesOf(comp) {
		if cv.Identifier == identifier {
			found, ok = cv.Value, true
		}
	}
	return found, ok
}
