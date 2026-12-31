// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

// listVars answers the instance variables of one scope.
type listVars struct {
	expr.BaseContext
	vars map[int]expr.Value
}

func (v listVars) Var(scope, id int) expr.Value { return v.vars[id] }

func newVars(vars map[int]expr.Value) listVars {
	return listVars{BaseContext: expr.BaseContext{R: expr.NewRand(1), W: &expr.Warner{}, N: scripttest.Names()}, vars: vars}
}

func dynamic(variable, scope int) expr.Config {
	return expr.Config{"$": "STUConfigVarDynamic", "m_identifier": variable, stuname.M_global: scope}
}

func configList(values ...any) expr.Config {
	return expr.Config{"$": stuname.STUConfigVarArray, "m_configVars": values}
}

// Catches: a list that keeps its null sources or nests its arrays instead of flattening them in order, as the client's list
// iterator does; and its value (slot 4) keeping the whole list: stock slot 4 of STUConfigVarArray gives its first
// config var's value, nothing for an empty list or a null first config var; only the reference (slot 5, EvaluateRef) is the
// whole list.
func TestConfigListFlattensSourcesAndRetainsArrayNullSlots(t *testing.T) {
	c := newVars(map[int]expr.Value{1: expr.Array{2, nil, expr.Array{3, 4}}})
	cfg := configList(nil, 1, dynamic(1, 0), configList(nil, 5, configList(6)), 7)
	got := expr.EvaluateRef(cfg, c)
	want := expr.Array{1, 2, nil, 3, 4, 5, 6, 7}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("list = %#v, want %#v", got, want)
	}
	if got := expr.EvaluateRef(configList(nil), c); !reflect.DeepEqual(got, expr.Array{}) {
		t.Fatalf("empty list = %#v, want an empty array", got)
	}
	if got := expr.Evaluate(cfg, c); got != nil {
		t.Fatalf("list value (slot 4) = %#v, want nothing: its first config var is null", got)
	}
	if got := expr.Evaluate(configList(1, dynamic(1, 0)), c); got != 1 {
		t.Fatalf("list value (slot 4) = %#v, want its first config var's value 1", got)
	}
	if got := expr.Evaluate(configList(nil), c); got != nil {
		t.Fatalf("empty list value (slot 4) = %#v, want nothing", got)
	}
}

// Catches: STUConfigVarGetArrayValue answering a scalar as a one-element list, or an index past the end or below zero with an element.
func TestConfigListIndexRequiresAnArrayAndUsesNativeIntegerConversion(t *testing.T) {
	c := newVars(nil)
	for _, tc := range []struct {
		name string
		list any
		at   any
		want expr.Value
	}{
		{"default first", configList(2, 4, 6, 8), nil, 2},
		{"half rounds up", configList(2, 4, 6, 8), 1.5, 6},
		{"past end", configList(2, 4, 6, 8), 4, nil},
		{"negative", configList(2, 4, 6, 8), -1, nil},
		{"empty", configList(), 0, nil},
		{"scalar is not array", 123, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := expr.Config{"$": stuname.STUConfigVarGetArrayValue, stuname.M_array: tc.list, "m_index": tc.at}
			if got := expr.Evaluate(cfg, c); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("indexed value = %#v, want %#v", got, tc.want)
			}
		})
	}
}

// countingVars counts the variable reads.
type countingVars struct {
	listVars
	reads *[]int
}

func (v countingVars) Var(scope, id int) expr.Value {
	*v.reads = append(*v.reads, id)
	return v.listVars.Var(scope, id)
}

// A config list's value (slot 4) is its first config var's value, and nothing when the list is empty or its first config var
// is null: STUConfigVarArray slot 4 evaluates only m_configVars[0],
// so what the later elements read or draw is not asked.
func TestAConfigListsValueEvaluatesItsFirstConfigVarOnly(t *testing.T) {
	var reads []int
	c := countingVars{newVars(map[int]expr.Value{1: expr.Array{2, 3}, 2: 9}), &reads}
	if got := expr.Evaluate(configList(dynamic(1, 0), dynamic(2, 0)), c); got != 2 || !reflect.DeepEqual(reads, []int{1}) {
		t.Fatalf("value %#v after reading %v, want 2 after reading variable 1 only", got, reads)
	}
	if got := expr.Evaluate(configList(nil, 1), c); got != nil {
		t.Fatalf("a list whose first config var is null has the value %#v, want nothing", got)
	}
}
