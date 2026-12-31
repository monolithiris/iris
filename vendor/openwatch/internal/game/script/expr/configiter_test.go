// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/expr"
)

func iterList(class string, values ...any) expr.Config {
	return expr.Config{"$": class, "m_configVars": values}
}

// Catches: the iterator lists of base STUConfigVarIterable read as the flattening config list (STUConfigVarArray). (the
// step of 7A9B800A, 482ABA91, 24BBD883, 4C8502B5) takes each child's value (slot 4) and ends at the first null child or child
// with no value; (45B0D2B2) takes each child's reference, Int 0 for a null child or none, to the end. The walker
// keeps an iterator's item whole, and slot 4 is the first item, nothing for none.
func TestIteratorListsStepAsTheirClientStep(t *testing.T) {
	c := newVars(map[int]expr.Value{1: expr.Array{2, 3}})
	empty := iterList("STUConfigVarArray")
	for _, class := range []string{"STUConfigVarEnumerationArray", "STUConfigVarColorArray", "STUConfigVarFloatArray", "STUConfigVarIntArray"} {
		got := expr.EvaluateRef(iterList(class, 1, dynamic(1, 0), 5, nil, 6), c)
		if want := (expr.Array{1, 2, 5}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v (child values, ending at the null child)", class, got, want)
		}
		got = expr.EvaluateRef(iterList(class, 1, empty, 6), c)
		if want := (expr.Array{1}); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v (ending at the child with no value)", class, got, want)
		}
		if got := expr.Evaluate(iterList(class, 7, 8), c); got != 7 {
			t.Errorf("%s value = %#v, want its first item 7", class, got)
		}
		if got := expr.Evaluate(iterList(class), c); got != nil {
			t.Errorf("%s empty value = %#v, want nothing", class, got)
		}
	}
	got := expr.EvaluateRef(iterList("STUConfigVarArrayDeep", 1, nil, dynamic(1, 0), empty, 4), c)
	if want := (expr.Array{1, 1, expr.Array{2, 3}, expr.Array{}, 4}); !reflect.DeepEqual(got, want) {
		t.Errorf("STUConfigVarArrayDeep = %#v, want %#v (references kept whole, a null child the element before it)", got, want)
	}
	if got := expr.Evaluate(iterList("STUConfigVarArrayDeep", nil, 9), c); got != 0 {
		t.Errorf("STUConfigVarArrayDeep value = %#v, want its first item Int 0 (a null child first: nothing before it)", got)
	}
}
