// SPDX-FileCopyrightText: Copyright (C) 2026 OpenWatch Team
// SPDX-License-Identifier: LicenseRef-OpenWatch-Snapshot-1.0

package expr_test

import (
	"testing"

	"openwatch/internal/game/script/expr"
	"openwatch/internal/game/script/scripttest"
	"openwatch/internal/game/stu/stuname"
)

func vec(x, y, z float64) expr.Config {
	return expr.Config{"$": "STUConfigVarVec3", "m_value": map[string]any{"x": x, "y": y, "z": z}}
}

// Catches: STUConfigVarProjectVectorToPlane left to Native or answered unlike: the vector less its dot with the
// normalised normal times the normal as given, unnormalised; along the normal a unit vector across it ((-y, x, 0) when |x| > FLT_EPSILON); a zero
// normal or a zero vector gives no value.
func TestPlaneProjectionAsStock(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		v, n expr.Config
		want expr.Value
	}{
		// a normal not of unit length: the dot with the normalised normal, the normal as given subtracted
		{"flatten", vec(3, 4, 5), vec(0, 2, 0), expr.Vec3{X: 3, Y: -4, Z: 5}},
		{"unit normal", vec(1, 1, 0), vec(0, 1, 0), expr.Vec3{X: 1}},
		{"along the normal", vec(2, 0, 0), vec(1, 0, 0), expr.Vec3{Y: 1}},
		{"straight up", vec(0, 3, 0), vec(0, 1, 0), expr.Vec3{Y: 0, Z: 1}},
		{"zero normal", vec(1, 2, 3), vec(0, 0, 0), nil},
		{"zero vector", vec(0, 0, 0), vec(0, 1, 0), nil},
	} {
		cfg := expr.Config{"$": stuname.STUConfigVarProjectVectorToPlane, stuname.M_vecToProject: tc.v, stuname.M_planeNormal: tc.n}
		if got := expr.Evaluate(cfg, newClassCtx()); got != tc.want {
			t.Errorf("%s: %#v, want %#v", tc.name, got, tc.want)
		}
	}
	for _, cfg := range instancesOf(t, stuname.STUConfigVarProjectVectorToPlane) {
		expr.Evaluate(cfg, newClassCtx()) // every data instance evaluates without a panic
	}
}

// Catches: STUConfigVarGetColorCodeString not giving 's "%02x%02x%02x%02x" over the packed colour's bytes R G B A, the empty
// text without a colour, or ffffffff for a value that is no colour.
func TestColorTextAsStock(t *testing.T) {
	t.Parallel()
	color := expr.Config{"$": "STUConfigVarColor", "m_value": map[string]any{"R": 1.0, "G": 0.5, "B": 0.0, "A": 1.0}}
	for _, tc := range []struct {
		cfg  expr.Config
		want string
	}{
		{expr.Config{"$": stuname.STUConfigVarGetColorCodeString, "m_color": color}, "ff7f00ff"},
		{expr.Config{"$": stuname.STUConfigVarGetColorCodeString}, ""},
		{expr.Config{"$": stuname.STUConfigVarGetColorCodeString, "m_color": vec(1, 2, 3)}, "ffffffff"},
	} {
		if got := expr.Evaluate(tc.cfg, newClassCtx()); got != tc.want {
			t.Errorf("%v: %#v, want %q", tc.cfg, got, tc.want)
		}
	}
}

// Catches: STUConfigVarGetPvPEntity answering anything but the null entity, and STUConfigVarClientScoped changing the
// value it scopes or answering without m_value.
func TestPvPEntityStubAndWorkshopScope(t *testing.T) {
	t.Parallel()
	for _, cfg := range instancesOf(t, stuname.STUConfigVarGetPvPEntity) {
		if got := expr.Evaluate(cfg, newClassCtx()); got != (expr.Entity{}) {
			t.Fatalf("9622CAD6: %#v", got)
		}
	}
	scoped := expr.Config{"$": stuname.STUConfigVarClientScoped, stuname.M_scope: 2, "m_value": vec(1, 2, 3)}
	if got := expr.Evaluate(scoped, newClassCtx()); got != (expr.Vec3{X: 1, Y: 2, Z: 3}) {
		t.Errorf("F4C77F4A: %#v", got)
	}
	if got := expr.Evaluate(expr.Config{"$": stuname.STUConfigVarClientScoped, stuname.M_scope: 1}, newClassCtx()); got != nil {
		t.Errorf("F4C77F4A without m_value: %#v", got)
	}
}

// petCtx asks the classes for entity 77, whose pet component names master (0: none); vars are the entities' own.
type petCtx struct {
	expr.BaseContext
	master  uint32
	vars    map[uint32]expr.Value
	setting expr.Value // the game's ruleset value for any setting
}

func (c petCtx) Owner() expr.Value { return expr.Entity{ID: 77} }
func (c petCtx) Var(scope, id int) expr.Value {
	if scope != expr.EntityScope {
		return nil
	}
	return c.vars[77]
}
func (c petCtx) Member(entity uint32, id int) expr.Value { return c.vars[entity] }
func (c petCtx) Asks() bool                              { return true }
func (c petCtx) Setting(int) expr.Value                  { return c.setting }
func (c petCtx) GameMode() uint64                        { return 0 }
func (c petCtx) Fact(class string, entity uint32, _ expr.Config) (expr.Value, bool) {
	if class != expr.PetOwnerClass || entity != 77 {
		return nil, false
	}
	return expr.Entity{ID: c.master}, true
}

// Catches: STUConfigVarGetRulesetHealthScalar not taking the pet master's scale when the entity has none of its own (: own var
// 0x254B, else the component-72 entity at +0xd8, its var), and its own scale not winning; a ruleset value of
// the setting being taken.
func TestScaleFallsBackToThePetMaster(t *testing.T) {
	t.Parallel()
	base := expr.BaseContext{R: expr.NewRand(1), W: &expr.Warner{}, N: scripttest.Names()}
	cfg := expr.Config{"$": stuname.STUConfigVarGetRulesetHealthScalar}
	for _, tc := range []struct {
		name    string
		master  uint32
		vars    map[uint32]expr.Value
		setting expr.Value
		want    expr.Value
	}{
		{"own", 90, map[uint32]expr.Value{77: 2.0, 90: 3.0}, nil, 2.0},
		{"master", 90, map[uint32]expr.Value{90: 1.5}, nil, 1.5},
		{"no master", 0, map[uint32]expr.Value{90: 1.5}, nil, 1.0},
		{"master without one", 90, map[uint32]expr.Value{}, nil, 1.0},
		{"ruleset ignored", 90, map[uint32]expr.Value{}, 4.0, 1.0},
	} {
		if got := expr.Evaluate(cfg, petCtx{BaseContext: base, master: tc.master, vars: tc.vars, setting: tc.setting}); got != tc.want {
			t.Errorf("%s: %#v, want %#v", tc.name, got, tc.want)
		}
	}
}
