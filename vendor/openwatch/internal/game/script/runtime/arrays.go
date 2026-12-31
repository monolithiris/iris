// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package runtime

import (
	"math"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// The array evaluators: pure functions of their fields, so every world answers them (the client's evaluators read no world).
const (
	// ClassLeast is STUConfigVarGetMinArrayValue: the least of the floats of m_array (an array's elements, nested arrays too, a
	// value of another type as the one element, a null as none), m_defaultValue when there are none (0 when that is not set).
	ClassLeast = stuname.STUConfigVarGetMinArrayValue
	// ClassElement is STUConfigVarGetArrayValue: the element m_index (an int, 0 when not set) of the array m_array; null
	// for a value that is no array and for an index past it.
	ClassElement = stuname.STUConfigVarGetArrayValue
	// ClassIndexOf is STUConfigVarGetIndexInArray: it evaluates m_item (+0x10), walks the
	// collection m_array (+0x18) with the client's collection walker and answers the
	// position of the first element equal to it as an int, -1 when there is none or the
	// value does not evaluate. Moira's Biotic Grasp (0F76 n165) asks it of the least of its list (#40[index of least]).
	ClassIndexOf = stuname.STUConfigVarGetIndexInArray
)

// arrayNative answers the array evaluators; ok is false for any other class.
func arrayNative(class string, cfg expr.Config, instance *Instance) (expr.Value, bool) {
	if instance == nil {
		return nil, false
	}
	switch class {
	case ClassLeast:
		return Least(cfg, instance), true
	case ClassElement:
		return Element(cfg, instance), true
	case ClassIndexOf:
		return IndexOf(cfg, instance), true
	}
	return nil, false
}

// Least is ClassLeast's value.
func Least(cfg expr.Config, instance *Instance) expr.Value {
	fallback := 0.0
	if cfg[stuname.M_defaultValue_A53100D5] != nil {
		fallback = expr.Float(instance.Evaluate(cfg[stuname.M_defaultValue_A53100D5], nil))
	}
	smallest, found := math.MaxFloat32, false
	var visit func(v expr.Value)
	visit = func(v expr.Value) {
		switch x := v.(type) {
		case nil:
		case expr.Array:
			for _, item := range x {
				visit(item)
			}
		default:
			// `
			found = true
			if f := expr.ToFloat(x, fallback); f < smallest {
				smallest = f
			}
		}
	}
	visit(instance.EvaluateRef(cfg[stuname.M_array], nil))
	if !found {
		return expr.F32(fallback)
	}
	return expr.F32(smallest)
}

// Element is ClassElement's value.
func Element(cfg expr.Config, instance *Instance) expr.Value {
	list, ok := instance.EvaluateRef(cfg[stuname.M_array], nil).(expr.Array) // a list read as a reference (slot 5), as expr STUConfigVarGetArrayValue
	if !ok {
		return nil
	}
	index := expr.Int(instance.Evaluate(cfg["m_index"], nil))
	if index < 0 || index >= len(list) {
		return nil
	}
	return list[index]
}

// IndexOf is ClassIndexOf's value.
func IndexOf(cfg expr.Config, instance *Instance) expr.Value {
	want := instance.Evaluate(cfg[stuname.M_item], nil)
	if want == nil {
		return expr.I32(-1)
	}
	for i, item := range expr.CollectionItems(instance.EvaluateRef(cfg[stuname.M_array], nil)) {
		if expr.Equal(item, want) {
			return expr.I32(int64(i))
		}
	}
	return expr.I32(-1)
}
