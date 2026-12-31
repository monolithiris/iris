// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"reflect"
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/stu/stuname"
)

// Catches: STUConfigVarGetCGLogicValue (a Workshop parameter read) passing its parameter through. The client's slot 5 clamps the
// resolved parameter to [m_minValue, m_maxValue] by type: ints to the truncated bounds, floats and vector
// components to max(min(v, max), min), lists item by item unless both bounds are 0, other values only when the range
// excludes 0. Absent bounds read as 0.
func TestWorkshopParameterIsClampedToItsRange(t *testing.T) {
	ival := func(v int) expr.Config { return expr.Config{"$": "STUConfigVarInt", "m_value": v} }
	fval := func(v float64) expr.Config { return expr.Config{"$": "STUConfigVarFloat", "m_value": v} }
	param := func(p expr.Value, lo, hi expr.Config) expr.Config {
		c := expr.Config{"$": stuname.STUConfigVarGetCGLogicValue, stuname.M_valueObject: p}
		if lo != nil {
			c[stuname.M_minValue] = lo
		}
		if hi != nil {
			c[stuname.M_maxValue] = hi
		}
		return c
	}
	cases := []struct {
		name    string
		written expr.Value
		lo, hi  expr.Config
		want    expr.Value
	}{
		{"int above max", 5000, ival(0), ival(999), 999},
		{"int below min", -3, ival(0), ival(999), 0},
		{"int inside", 42, ival(0), ival(999), 42},
		{"int, no range", 42, nil, nil, 0},
		{"float above", 30.0, fval(0.1), ival(20), 20.0},
		{"float below", 0.0, fval(0.5), ival(20), 0.5},
		{"vector", expr.Vec3{X: -5, Y: 1, Z: 50}, ival(-2), ival(10), expr.Vec3{X: -2, Y: 1, Z: 10}},
		{"bool, range holds 0", true, ival(-1), ival(1), true},
		{"bool, range above 0", true, ival(2), ival(5), 2.0},
		{"entity, no range", expr.Entity{}, nil, nil, expr.Entity{}},
		{"nothing", nil, ival(0), ival(10), nil},
	}
	for _, c := range cases {
		vars := newVars(map[int]expr.Value{1: c.written})
		if c.written == nil {
			vars = newVars(map[int]expr.Value{})
		}
		if got := expr.Evaluate(param(dynamic(1, 0), c.lo, c.hi), vars); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %#v, want %#v", c.name, got, c.want)
		}
	}
}
